package main

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const address = "127.0.0.1:17849"

type state struct {
	Phase    string
	Message  string
	Balance  float64
	GPU      string
	Cost     float64
	Started  time.Time
	Deadline time.Time
}
type app struct {
	mu        sync.Mutex
	operation sync.Mutex
	client    *VastClient
	state     state
	beat      time.Time
	proxy     *httputil.ReverseProxy
	cancelled bool
	autoPS3   bool
	prepared  map[int]bool
	token     string
}

func (a *app) set(p, m string) { a.mu.Lock(); a.state.Phase = p; a.state.Message = m; a.mu.Unlock() }
func (a *app) list() ([]Instance, error) {
	all, e := a.client.ListInstances()
	var own []Instance
	for _, i := range all {
		if strings.HasPrefix(i.Label, labelPrefix+"-until-") || strings.HasPrefix(i.Label, "game-jota-steam-until-") {
			own = append(own, i)
		}
	}
	return own, e
}
func (a *app) pause() {
	a.set("closing", "Pausando GPU (mantendo jogos no disco)…")
	a.mu.Lock()
	a.proxy = nil
	a.mu.Unlock()
	list, e := a.list()
	if e != nil || len(list) == 0 {
		a.set("error", "Nenhuma GPU ativa para pausar.")
		return
	}
	for _, i := range list {
		if note, err := a.preservePS3(i); err != nil || note != "" {
			a.set("error", "Não foi possível enviar saves ao R2; pausa cancelada. Tente novamente.")
			return
		}
		delete(a.prepared, i.ID)
		if err := a.client.SetInstanceState(i.ID, "stopped"); err != nil {
			a.set("error", "Não foi possível pausar a GPU. Tente novamente.")
			return
		}
	}
	a.set("paused", "GPU pausada • Jogos mantidos no disco (apenas armazenamento segue cobrando)")
}
func (a *app) destroy(message string) {
	preserved := map[int]bool{}
	note := ""
	a.mu.Lock()
	a.proxy = nil
	a.mu.Unlock()
	a.set("closing", "Encerrando e confirmando destruição…")
	for {
		list, e := a.list()
		if e == nil && len(list) == 0 {
			a.mu.Lock()
			a.state.Cost = 0
			a.state.Deadline = time.Time{}
			a.mu.Unlock()
			a.set("ended", message+note+" • GPU destruída: $0.00/h")
			return
		}
		if e == nil {
			for _, i := range list {
				if !preserved[i.ID] {
					n, err := a.preservePS3(i)
					if err != nil {
						if time.Now().Before(deadline(i)) {
							a.set("closing", err.Error())
							continue
						}
						n = " • Prazo de 6h atingido; não foi possível confirmar backup dos saves"
					}
					note = n
					preserved[i.ID] = true
				}
				_ = a.client.DestroyInstance(i.ID)
			}
		}
		a.set("closing", "Destruição pendente. Tentando novamente automaticamente…")
		time.Sleep(5 * time.Second)
	}
}
func deadline(i Instance) time.Time {
	var epoch int64
	if _, e := fmt.Sscanf(strings.TrimPrefix(strings.TrimPrefix(i.Label, labelPrefix+"-until-"), "game-jota-steam-until-"), "%d", &epoch); e == nil && epoch > 0 {
		return time.Unix(epoch, 0)
	}
	if i.StartDate > 0 {
		return time.Unix(int64(i.StartDate), 0).Add(6 * time.Hour)
	}
	return time.Now() // Unknown age: fail closed instead of granting another six hours.
}
func (a *app) initialize() {
	a.operation.Lock()
	defer a.operation.Unlock()
	u, e := a.client.GetUser()
	if e == nil {
		a.mu.Lock()
		a.state.Balance = u.Credit
		a.mu.Unlock()
	}
	list, e := a.list()
	if e != nil {
		a.set("error", "Não foi possível verificar sessões existentes. Nenhuma GPU nova foi criada.")
		return
	}
	if len(list) > 0 {
		i := list[0]
		a.mu.Lock()
		a.state.GPU = i.GPUName
		a.state.Cost = i.DphTotal
		a.state.Deadline = deadline(i)
		a.autoPS3 = true
		a.mu.Unlock()
		a.set("existing", "Sua sessão está disponível")
		return
	}
	a.set("choose", "Escolha como deseja iniciar seu console")
}
func (a *app) startProvision(autoPS3 bool) {
	a.operation.Lock()
	defer a.operation.Unlock()
	a.mu.Lock()
	a.autoPS3 = autoPS3
	a.cancelled = false
	a.state.Started = time.Now()
	a.mu.Unlock()
	a.set("search", "Buscando GPU no Brasil…")
	if selkiesPassword() == "" {
		a.set("error", "Senha do Selkies não configurada no PC.")
		return
	}
	if autoPS3 {
		if _, err := loadR2(); err != nil {
			a.set("error", err.Error())
			return
		}
		if _, _, err := sshIdentity(); err != nil {
			a.set("error", "Não foi possível preparar acesso SSH")
			return
		}
	}
	offers, e := a.client.SearchOffers(40, 0.25)
	if e != nil || len(offers) == 0 {
		a.set("error", "Nenhuma GPU disponível até US$ 0,25/h. Tente novamente em instantes.")
		return
	}
	created := false
	for idx, o := range offers {
		a.mu.Lock()
		cancelled := a.cancelled
		a.mu.Unlock()
		if cancelled {
			a.destroy("Sessão cancelada")
			return
		}
		a.mu.Lock()
		a.state.GPU = o.GPUName
		a.state.Cost = o.DphTotal
		a.state.Deadline = time.Now().Add(6 * time.Hour)
		end := a.state.Deadline
		a.mu.Unlock()
		a.set("creating", fmt.Sprintf("Criando instância (%d/%d: %s)…", idx+1, len(offers), o.GPUName))
		_, e = a.client.CreateInstance(o.ID, 40, defaultImage, fmt.Sprintf("%s-until-%d", labelPrefix, end.Unix()))
		if e == nil {
			created = true
			break
		}
		// A timed-out response may still have created a billable instance.
		existing, verifyErr := a.list()
		if verifyErr != nil {
			break
		}
		for _, instance := range existing {
			if instance.Label == fmt.Sprintf("%s-until-%d", labelPrefix, end.Unix()) {
				created = true
				break
			}
		}
		if created {
			break
		}
	}
	if !created {
		time.Sleep(5 * time.Second)
		a.destroy("Nenhuma GPU aceitou a criação agora. Tente novamente.")
		return
	}
	a.connect()
}
func (a *app) connect() {
	a.set("loading", "Baixando imagem / iniciando…")
	end := time.Now().Add(30 * time.Minute)
	for time.Now().Before(end) {
		a.mu.Lock()
		closed := a.cancelled || time.Since(a.beat) > 45*time.Second
		expired := time.Now().After(a.state.Deadline)
		a.mu.Unlock()
		if closed || expired {
			a.destroy("Sessão encerrada")
			return
		}
		list, e := a.list()
		if e == nil {
			for _, i := range list {
				a.mu.Lock()
				wantPS3 := a.autoPS3
				a.mu.Unlock()
				if wantPS3 && i.ActualStatus == "running" {
					if err := a.preparePS3(i); err != nil {
						a.set("loading", "Preparando PS3: SSH, jogo e saves do R2…")
						continue
					}
				}
				pm := i.Ports["8080/tcp"]
				if i.ActualStatus != "running" || len(pm) == 0 || net.ParseIP(i.PublicIPAddr) == nil {
					continue
				}
				target, e := url.Parse("https://" + net.JoinHostPort(i.PublicIPAddr, pm[0].HostPort))
				if e != nil {
					continue
				}
				a.set("connecting", "Conectando ao Selkies…")
				// Self-signed TLS is accepted only for the selected Selkies endpoint, never the Vast API.
				tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ResponseHeaderTimeout: 15 * time.Second}
				check := &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
				req, _ := http.NewRequest("GET", target.String(), nil)
				req.SetBasicAuth("ubuntu", selkiesPassword())
				resp, err := check.Do(req)
				if err != nil {
					tr.CloseIdleConnections()
					continue
				}
				resp.Body.Close()
				if resp.StatusCode != 200 {
					tr.CloseIdleConnections()
					continue
				}
				p := httputil.NewSingleHostReverseProxy(target)
				original := p.Director
				p.Director = func(r *http.Request) {
					original(r)
					r.Host = target.Host
					r.Header.Del("Cookie")
					r.SetBasicAuth("ubuntu", selkiesPassword())
					if r.Header.Get("Origin") != "" {
						r.Header.Set("Origin", target.String())
					}
				}
				p.Transport = tr
				p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) { http.Error(w, "Stream indisponível", 502) }
				a.mu.Lock()
				a.proxy = p
				a.mu.Unlock()
				a.set("playing", "Boa partida!")
				go a.monitor(check, target)
				return
			}
		}
		time.Sleep(4 * time.Second)
	}
	a.destroy("Tempo esgotado ao iniciar o Selkies")
}
func (a *app) handler(w http.ResponseWriter, r *http.Request) {
	if r.Host != address {
		http.Error(w, "Host inválido", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/ui/" {
		if r.URL.Query().Get("key") != a.token {
			http.Error(w, "Acesso negado", 403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "jota", Value: a.token, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
		a.mu.Lock()
		if a.state.Phase == "playing" {
			a.state.Phase = "existing"
			a.state.Message = "Sua sessão está disponível"
		}
		a.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, ui)
		return
	}
	cookie, e := r.Cookie("jota")
	if e != nil || cookie.Value != a.token {
		http.Error(w, "Acesso negado", 403)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/ui/") {
		if r.Method != "POST" || r.Header.Get("Origin") != "http://"+address {
			http.Error(w, "Método inválido", 403)
			return
		}
		switch r.URL.Path {
		case "/ui/state":
			a.mu.Lock()
			a.beat = time.Now()
			s := a.state
			a.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(s)
		case "/ui/retry":
			go func() {
				a.mu.Lock()
				allowed := a.state.Phase == "error" || a.state.Phase == "ended"
				if allowed {
					a.cancelled = false
					a.state.Phase = "loading"
					a.state.Started = time.Now()
				}
				a.mu.Unlock()
				if allowed {
					a.initialize()
				}
			}()
			w.WriteHeader(202)
		case "/ui/start-ps3":
			go a.startProvision(true)
			w.WriteHeader(202)
		case "/ui/start-clean":
			go a.startProvision(false)
			w.WriteHeader(202)
		case "/ui/continue":
			go func() {
				a.operation.Lock()
				defer a.operation.Unlock()
				a.mu.Lock()
				phase := a.state.Phase
				a.mu.Unlock()
				if phase == "existing" || phase == "paused" {
					if list, e := a.list(); e == nil && len(list) > 0 {
						if list[0].ActualStatus != "running" {
							a.set("loading", "Religando GPU pausada…")
							_ = a.client.SetInstanceState(list[0].ID, "running")
						}
					}
					a.connect()
				}
			}()
			w.WriteHeader(202)
		case "/ui/pause":
			a.mu.Lock()
			a.cancelled = true
			a.mu.Unlock()
			go func() {
				a.operation.Lock()
				defer a.operation.Unlock()
				a.pause()
				a.mu.Lock()
				a.cancelled = false
				a.mu.Unlock()
			}()
			w.WriteHeader(202)
		case "/ui/restart":
			a.mu.Lock()
			a.cancelled = true
			a.mu.Unlock()
			go func() {
				a.operation.Lock()
				a.destroy("Reiniciando sessão")
				a.mu.Lock()
				a.cancelled = false
				a.state.Phase = "loading"
				a.state.Started = time.Now()
				a.mu.Unlock()
				a.operation.Unlock()
				a.initialize()
			}()
			w.WriteHeader(202)
		case "/ui/stop":
			a.mu.Lock()
			a.cancelled = true
			a.mu.Unlock()
			go func() { a.operation.Lock(); defer a.operation.Unlock(); a.destroy("Sessão encerrada") }()
			w.WriteHeader(202)
		default:
			http.NotFound(w, r)
		}
		return
	}
	a.mu.Lock()
	p := a.proxy
	a.mu.Unlock()
	if p == nil {
		http.Error(w, "Stream não conectado", 503)
		return
	}
	p.ServeHTTP(w, r)
}
func main() {
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	if len(os.Args) > 1 && os.Args[1] == "guardian" {
		guardian()
		return
	}
	ln, e := net.Listen("tcp", address)
	if e != nil {
		if b, err := os.ReadFile(filepath.Join(dir, "launcher-session")); err == nil {
			_ = openApp(string(b), dir)
		}
		return
	}
	defer ln.Close()
	key, keyErr := loadAPIKey()
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		return
	}
	a := &app{client: &VastClient{APIKey: key, HTTP: &http.Client{Timeout: 20 * time.Second}}, token: hex.EncodeToString(b), beat: time.Now(), state: state{Phase: "loading", Message: "Consultando saldo e sessões…", Started: time.Now()}}
	sessionURL := "http://" + address + "/ui/?key=" + a.token
	if e = os.WriteFile(filepath.Join(dir, "launcher-session"), []byte(sessionURL), 0600); e != nil {
		return
	}
	defer os.Remove(filepath.Join(dir, "launcher-session"))
	go http.Serve(ln, http.HandlerFunc(a.handler))
	if e = openApp("http://"+address+"/ui/?key="+a.token, dir); e != nil {
		return
	}
	if keyErr != nil {
		a.set("error", "Chave Vast.ai não encontrada em C:\\game-jota\\vast_api_key")
	} else {
		go a.initialize()
	}
	for {
		time.Sleep(5 * time.Second)
		a.mu.Lock()
		stale := time.Since(a.beat) > 45*time.Second
		expired := !a.state.Deadline.IsZero() && time.Now().After(a.state.Deadline)
		a.mu.Unlock()
		if stale || expired {
			a.operation.Lock()
			if key != "" {
				a.destroy("Sessão encerrada automaticamente")
			}
			a.operation.Unlock()
			if stale {
				return
			}
		}
	}
}

// A separate Windows scheduled task recovers after launcher crashes or reboot.
func guardian() {
	lock, e := net.Listen("tcp", address)
	if e != nil {
		return
	}
	defer lock.Close()
	key, e := loadAPIKey()
	if e != nil {
		return
	}
	a := &app{client: &VastClient{APIKey: key, HTTP: &http.Client{Timeout: 20 * time.Second}}}
	list, e := a.list()
	if e != nil {
		return
	}
	if len(list) > 0 {
		a.destroy("Sessão recuperada pelo guardião")
	}
}

func selkiesPassword() string {
	exe, _ := os.Executable()
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "selkies_password"))
	return strings.TrimSpace(string(b))
}

// Detect a dead stream even when the console window itself is still responsive.
func (a *app) monitor(client *http.Client, target *url.URL) {
	failures := 0
	for {
		time.Sleep(20 * time.Second)
		a.mu.Lock()
		playing := a.state.Phase == "playing"
		a.mu.Unlock()
		if !playing {
			return
		}
		req, _ := http.NewRequest("GET", target.String(), nil)
		req.SetBasicAuth("ubuntu", selkiesPassword())
		resp, err := client.Do(req)
		ok := err == nil && resp.StatusCode == 200
		if resp != nil {
			resp.Body.Close()
		}
		if ok {
			failures = 0
		} else {
			failures++
		}
		if failures >= 3 {
			a.operation.Lock()
			a.mu.Lock()
			playing = a.state.Phase == "playing"
			a.mu.Unlock()
			if playing {
				a.destroy("Conexão com o Selkies perdida")
			}
			a.operation.Unlock()
			return
		}
	}
}

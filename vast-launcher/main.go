package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	vastAPIBase   = "https://console.vast.ai/api/v0"
	vastAPIBaseV1 = "https://console.vast.ai/api/v1"
	defaultImage  = "ghcr.io/fernandes-yuri/game-jota-ps3:latest"
	labelPrefix   = "game-jota-ps3"
)

type UserInfo struct {
	Email   string  `json:"email"`
	Credit  float64 `json:"credit"`
	Balance float64 `json:"balance"`
}

type Offer struct {
	CPUName     string  `json:"cpu_name"`
	CPUCores    float64 `json:"cpu_cores_effective"`
	CPUGHz      float64 `json:"cpu_ghz"`
	ID          int     `json:"id"`
	GPUName     string  `json:"gpu_name"`
	NumGPUs     int     `json:"num_gpus"`
	GPURAM      float64 `json:"gpu_ram"`
	DphTotal    float64 `json:"dph_total"`
	InetDown    float64 `json:"inet_down"`
	InetUp      float64 `json:"inet_up"`
	Reliability float64 `json:"reliability2"`
	Geolocation string  `json:"geolocation"`
	DiskSpace   float64 `json:"disk_space"`
}

type Instance struct {
	ID           int                      `json:"id"`
	StartDate    float64                  `json:"start_date"`
	Label        string                   `json:"label"`
	ActualStatus string                   `json:"actual_status"`
	GPUName      string                   `json:"gpu_name"`
	DphTotal     float64                  `json:"dph_total"`
	PublicIPAddr string                   `json:"public_ipaddr"`
	SSHHost      string                   `json:"ssh_host"`
	SSHPort      int                      `json:"ssh_port"`
	Ports        map[string][]PortMapping `json:"ports"`
}

type PortMapping struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

type VastClient struct {
	APIKey string
	HTTP   *http.Client
}

func loadAPIKey() (string, error) {
	if env := strings.TrimSpace(os.Getenv("VAST_API_KEY")); env != "" {
		return env, nil
	}
	candidates := []string{
		`C:\game-jota\vast_api_key`,
		filepath.Join(filepath.Dir(os.Args[0]), "vast_api_key"),
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "vastai", "vast_api_key"))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err == nil {
			key := strings.TrimSpace(string(data))
			if key != "" {
				return key, nil
			}
		}
	}
	return "", fmt.Errorf("API key da Vast.ai não encontrada. Salve sua chave em C:\\game-jota\\vast_api_key")
}

func (c *VastClient) doURL(method, fullURL string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, fullURL, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, resp.StatusCode, err
}

func (c *VastClient) do(method, path string, body any) ([]byte, int, error) {
	return c.doURL(method, vastAPIBase+path, body)
}

func (c *VastClient) GetUser() (*UserInfo, error) {
	data, code, err := c.do("GET", "/users/current/", nil)
	if err != nil {
		return nil, err
	}
	if code >= 300 {
		return nil, fmt.Errorf("Vast.ai retornou HTTP %d", code)
	}
	var u UserInfo
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *VastClient) ListInstances() ([]Instance, error) {
	data, code, err := c.doURL("GET", vastAPIBaseV1+"/instances/", nil)
	if err != nil {
		return nil, err
	}
	if code >= 300 {
		return nil, fmt.Errorf("Vast.ai retornou HTTP %d", code)
	}
	var resp struct {
		Instances *[]Instance `json:"instances"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	if resp.Instances == nil {
		return nil, fmt.Errorf("Vast.ai retornou lista de instâncias inválida")
	}
	return *resp.Instances, nil
}

func (c *VastClient) searchOffersInRegions(diskGB int, maxDph float64, regions []string) ([]Offer, error) {
	q := map[string]any{
		"verified":          map[string]any{"eq": true},
		"external":          map[string]any{"eq": false},
		"rentable":          map[string]any{"eq": true},
		"rented":            map[string]any{"eq": false},
		"num_gpus":          map[string]any{"eq": 1},
		"disk_space":        map[string]any{"gte": diskGB},
		"inet_down":         map[string]any{"gte": 200},
		"reliability2":      map[string]any{"gte": 0.95},
		"dph_total":         map[string]any{"lte": maxDph},
		"order":             [][]string{{"cpu_ghz", "desc"}, {"cpu_cores_effective", "desc"}, {"dph_total", "asc"}},
		"type":              "on-demand",
		"limit":             30,
		"allocated_storage": diskGB,
	}
	if len(regions) > 0 {
		q["geolocation"] = map[string]any{"in": regions}
	}
	qb, _ := json.Marshal(q)
	path := "/bundles/?q=" + url.QueryEscape(string(qb))
	data, code, err := c.do("GET", path, nil)
	if err != nil {
		return nil, err
	}
	if code >= 300 {
		return nil, fmt.Errorf("Vast.ai retornou HTTP %d", code)
	}
	var resp struct {
		Offers []Offer `json:"offers"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	var filtered []Offer
	for _, o := range resp.Offers {
		if o.DphTotal > 0 && o.DphTotal <= maxDph {
			filtered = append(filtered, o)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		si, sj := cpuScore(filtered[i]), cpuScore(filtered[j])
		if si != sj {
			return si > sj
		}
		return filtered[i].DphTotal < filtered[j].DphTotal
	})
	return filtered, nil
}

func (c *VastClient) SearchOffers(diskGB int, maxDph float64) ([]Offer, error) {
	tiers := [][]string{
		{"BR"},
		{"US", "CA", "CL", "AR", "CO"},
		nil,
	}
	var all []Offer
	seen := map[int]bool{}
	var lastErr error
	for _, regions := range tiers {
		offers, err := c.searchOffersInRegions(diskGB, maxDph, regions)
		if err != nil {
			lastErr = err
			continue
		}
		for _, o := range offers {
			if !seen[o.ID] {
				seen[o.ID] = true
				all = append(all, o)
			}
		}
	}
	if len(all) == 0 {
		return nil, lastErr
	}
	return all, nil
}

func (c *VastClient) CreateInstance(offerID, diskGB int, image, label string) (int, error) {
	payload := map[string]any{
		"client_id": "me",
		"image":     image,
		"disk":      diskGB,
		"label":     label,
		"runtype":   "ssh",
		"onstart":   selkiesBoot,
		"env": map[string]string{
			"-p 8080:8080":          "1",
			"PASSWD":                selkiesPassword(),
			"SELKIES_ENABLE_RESIZE": "true",
		},
	}
	path := fmt.Sprintf("/asks/%d/", offerID)
	data, code, err := c.do("PUT", path, payload)
	if err != nil {
		return 0, err
	}
	if code >= 300 {
		return 0, fmt.Errorf("Vast.ai retornou HTTP %d", code)
	}
	var resp struct {
		Success     bool `json:"success"`
		NewContract int  `json:"new_contract"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return 0, err
	}
	if !resp.Success || resp.NewContract == 0 {
		return 0, fmt.Errorf("Vast.ai não confirmou a criação")
	}
	return resp.NewContract, nil
}

func (c *VastClient) SetInstanceState(id int, state string) error {
	path := fmt.Sprintf("/instances/%d/", id)
	data, code, err := c.do("PUT", path, map[string]string{"state": state})
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("HTTP %d: %s", code, string(data))
	}
	return nil
}

func (c *VastClient) DestroyInstance(id int) error {
	path := fmt.Sprintf("/instances/%d/", id)
	_, code, err := c.do("DELETE", path, nil)
	if err != nil {
		return err
	}
	if code >= 300 {
		return fmt.Errorf("Vast.ai retornou HTTP %d", code)
	}
	return nil
}

// Selkies 2.2.1 persists env line-by-line, breaking on Vast's multiline SSH
// variables. Keep complete values by using NUL delimiters before s6 starts.
const selkiesBoot = `install -d -o root -g root -m 0755 /run/sshd && ssh-keygen -A && (/usr/sbin/sshd || true) && python3 -c 'from pathlib import Path; p=Path("/etc/container-entrypoint.sh"); s=p.read_text(); old="env | sort | while IFS= read -r kv; do"; new="env -0 | sort -z | while IFS= read -r -d "+chr(39)+chr(39)+" kv; do"; assert old in s or new in s, "Unsupported Selkies entrypoint"; p.write_text(s.replace(old,new))' && (nohup /etc/container-entrypoint.sh >/var/log/selkies.log 2>&1 </dev/null &)`

// CPU throughput is a preference within each geographic tier, never a price override.
func cpuScore(o Offer) float64 {
	cores := o.CPUCores
	if cores > 8 {
		cores = 8
	}
	return cores * o.CPUGHz
}

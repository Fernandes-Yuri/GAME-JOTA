package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestInstanceEndpointsAndScope(t *testing.T) {
	var paths []string
	c := &VastClient{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		body := `{"instances":[{"id":7,"label":"game-jota-steam-until-99"},{"id":8,"label":"unrelated"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}}
	a := &app{client: c}
	list, e := a.list()
	if e != nil || len(list) != 1 || list[0].ID != 7 {
		t.Fatalf("scope failed: %v %v", list, e)
	}
	if e = c.DestroyInstance(7); e != nil {
		t.Fatal(e)
	}
	if strings.Join(paths, ",") != "GET /api/v1/instances/,DELETE /api/v0/instances/7/" {
		t.Fatal(paths)
	}
}
func TestControlAuthorization(t *testing.T) {
	a := &app{token: "test", state: state{Phase: "existing"}}
	for _, tc := range []struct {
		host, origin, cookie, method string
		want                         int
	}{{address, "http://" + address, "test", "POST", 200}, {address, "http://evil", "test", "POST", 403}, {"evil", "http://" + address, "test", "POST", 403}, {address, "http://" + address, "bad", "POST", 403}, {address, "http://" + address, "test", "GET", 403}} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+"/ui/state", nil)
		r.Header.Set("Origin", tc.origin)
		r.AddCookie(&http.Cookie{Name: "jota", Value: tc.cookie})
		w := httptest.NewRecorder()
		a.handler(w, r)
		if w.Code != tc.want {
			t.Fatalf("%+v: %d", tc, w.Code)
		}
	}
}
func TestDeadlineSurvivesRestart(t *testing.T) {
	expected := time.Now().Add(-time.Minute).Unix()
	i := Instance{Label: fmt.Sprintf("%s-until-%d", labelPrefix, expected)}
	if deadline(i).Unix() != expected {
		t.Fatal("deadline reset")
	}
}
func TestDestroyDoesNotClaimZeroOnAPIFailure(t *testing.T) {
	calls := 0
	a := &app{state: state{Cost: .2}}
	a.client = &VastClient{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, fmt.Errorf("offline")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"instances":[]}`)), Header: make(http.Header)}, nil
	})}}
	done := make(chan struct{})
	go func() { a.destroy("done"); close(done) }()
	time.Sleep(50 * time.Millisecond)
	a.mu.Lock()
	if a.state.Cost == 0 || a.state.Phase == "ended" {
		t.Error("false zero cost")
	}
	a.mu.Unlock()
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		t.Fatal("cleanup did not recover")
	}
}

func TestCreatePayload(t *testing.T) {
	c := &VastClient{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(data, &payload); err != nil {
			t.Fatal(err)
		}
		if r.Method != "PUT" || r.URL.Path != "/api/v0/asks/99/" || payload["runtype"] != "ssh" || payload["onstart"] != selkiesBoot {
			t.Fatal("wrong provisioning contract")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"new_contract":123}`)), Header: make(http.Header)}, nil
	})}}
	id, err := c.CreateInstance(99, 160, defaultImage, "test")
	if err != nil || id != 123 {
		t.Fatalf("%d %v", id, err)
	}
}

func TestLegacyDeadlineAndMalformedList(t *testing.T) {
	start := time.Now().Add(-7 * time.Hour).Unix()
	if !deadline(Instance{StartDate: float64(start)}).Before(time.Now()) {
		t.Fatal("old session extended")
	}
	c := &VastClient{HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":false}`)), Header: make(http.Header)}, nil
	})}}
	if _, err := c.ListInstances(); err == nil {
		t.Fatal("malformed response mistaken for zero instances")
	}
}

func TestOffersKeepBudgetRegionsAndCPUPreference(t *testing.T) {
	calls := 0
	c := &VastClient{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var q map[string]any
		if err := json.Unmarshal([]byte(r.URL.Query().Get("q")), &q); err != nil {
			t.Fatal(err)
		}
		if q["allocated_storage"] != float64(40) {
			t.Fatal("wrong disk")
		}
		bodies := []string{
			`{"offers":[{"id":1,"dph_total":0.1,"cpu_cores_effective":4,"cpu_ghz":2},{"id":2,"dph_total":0.25,"cpu_cores_effective":12,"cpu_ghz":4},{"id":3,"dph_total":0.251,"cpu_cores_effective":64,"cpu_ghz":5}]}`,
			`{"offers":[{"id":4,"dph_total":0.1,"cpu_cores_effective":16,"cpu_ghz":5}]}`,
			`{"offers":[{"id":4,"dph_total":0.1},{"id":5,"dph_total":0.2}]}`,
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(bodies[calls-1])), Header: make(http.Header)}, nil
	})}}
	offers, err := c.SearchOffers(40, .25)
	if err != nil || calls != 3 || len(offers) != 4 {
		t.Fatalf("offers: %v %v calls %d", offers, err, calls)
	}
	for n, id := range []int{2, 1, 4, 5} {
		if offers[n].ID != id {
			t.Fatalf("tier or CPU order changed: %v", offers)
		}
	}
}
func TestPS3BootAndLegacyDeadline(t *testing.T) {
	if !strings.Contains(selkiesBoot, "install -d -o root -g root -m 0755 /run/sshd") || !strings.Contains(selkiesBoot, "env -0 | sort -z") || !strings.Contains(selkiesBoot, "nohup /etc/container-entrypoint.sh") || strings.Contains(selkiesBoot, "&& exec /etc/container-entrypoint.sh") {
		t.Fatal("SSH boot would block or corrupt multiline env")
	}
	if deadline(Instance{Label: "game-jota-steam-until-123"}).Unix() != 123 {
		t.Fatal("legacy deadline lost")
	}
	if !isPS3(Instance{Label: "game-jota-ps3-until-123"}) || isPS3(Instance{Label: "game-jota-steam-until-123"}) {
		t.Fatal("save scope incorrect")
	}
}

func TestCPUClockBeatsExcessThreads(t *testing.T) {
	if cpuScore(Offer{CPUCores: 8, CPUGHz: 4}) <= cpuScore(Offer{CPUCores: 32, CPUGHz: 2.4}) {
		t.Fatal("Slow many-core server displaced stronger CPU cores")
	}
}

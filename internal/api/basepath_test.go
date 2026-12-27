package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"joplin-go/internal/model"
)

func TestBasePathPrefix(t *testing.T) {
	cfg := *testServer.Cfg
	cfg.BaseURL = "https://cloud.example.com/joplin"
	svc := model.New(testServer.DB, &cfg)
	srv := httptest.NewServer(NewRouter(svc))
	defer srv.Close()

	for _, p := range []string{"/joplin/api/ping", "/api/ping"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(b) == "" {
			t.Fatalf("%s -> %d %s", p, resp.StatusCode, b)
		}
	}
}

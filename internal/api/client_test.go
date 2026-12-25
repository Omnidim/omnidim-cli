package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Omnidim/omnidim-cli/internal/exit"
)

func TestTheKeyIsNeverSentOverPlainHTTP(t *testing.T) {
	for address, allowed := range map[string]bool{
		"https://api.example.com":   true,
		"http://localhost:8069":     true,
		"http://127.0.0.1:8069":     true,
		"http://api.example.com":    false,
		"http://localhost.evil.com": false,
		"ftp://localhost":           false,
		"api.example.com":           false,
	} {
		t.Setenv("OMNIDIM_BASE_URL", address)
		if _, err := New("key"); (err == nil) != allowed {
			t.Errorf("%s: allowed %v, error %v", address, allowed, err)
		}
	}
}

func TestARedirectDoesNotReceiveTheRequest(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	first := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer first.Close()
	t.Setenv("OMNIDIM_BASE_URL", first.URL)
	client, err := New("key")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(context.Background(), Request{Method: "POST", Path: "/calls"}); err == nil || reached {
		t.Fatalf("error %v, reached the other server: %v", err, reached)
	}
}

func TestStatusBecomesAnExitCode(t *testing.T) {
	for status, want := range map[int]exit.Code{401: exit.NotSignedIn, 400: exit.WrongInput, 422: exit.WrongInput, 403: exit.APIError, 404: exit.APIError, 500: exit.APIError} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		t.Setenv("OMNIDIM_BASE_URL", server.URL)
		client, err := New("key")
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Do(context.Background(), Request{Method: "GET", Path: "/", ReadOnly: true})
		var failed *exit.Error
		if !errors.As(err, &failed) || failed.Code != want {
			t.Errorf("status %d gave %v, want code %d", status, err, want)
		}
		server.Close()
	}
}

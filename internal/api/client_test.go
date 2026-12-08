package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetSendsHeadersAndUnwrapsEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Zoho-oauthtoken tok1" {
			t.Errorf("auth header %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json; version=2.0" {
			t.Errorf("accept header %q", got)
		}
		if r.URL.Path != "/api/monitors/status/count" || r.URL.Query().Get("x") != "1" {
			t.Errorf("url %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"up":{"count":3}}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/api", Token: func(context.Context, bool) (string, error) { return "tok1", nil }}
	data, err := c.Get(context.Background(), "/monitors/status/count", url.Values{"x": {"1"}})
	if err != nil || string(data) != `{"up":{"count":3}}` {
		t.Fatalf("data=%s err=%v", data, err)
	}
}

func TestGetRefreshesOnceOn401(t *testing.T) {
	var calls, forced int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if r.Header.Get("Authorization") != "Zoho-oauthtoken new" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"code":401,"message":"invalid oauth token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: func(_ context.Context, force bool) (string, error) {
		if force {
			atomic.AddInt32(&forced, 1)
			return "new", nil
		}
		return "old", nil
	}}
	if _, err := c.Get(context.Background(), "x", nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || forced != 1 {
		t.Errorf("calls=%d forced=%d", calls, forced)
	}
}

func TestGetErrors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantCode int
		wantHTTP int
	}{
		{"api error code", 200, `{"code":1002,"message":"Monitor does not exist."}`, 1002, 200},
		{"not found", 404, `{"code":1002,"message":"Monitor does not exist."}`, 1002, 404},
		{"not json", 502, `<html>bad gateway</html>`, -1, 502},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c := &Client{BaseURL: srv.URL, Retries: -1, Token: func(context.Context, bool) (string, error) { return "t", nil }}
			_, err := c.Get(context.Background(), "x", nil)
			var ae *Error
			if !errors.As(err, &ae) || ae.Code != tt.wantCode || ae.HTTPStatus != tt.wantHTTP {
				t.Errorf("err=%v", err)
			}
		})
	}
}

func TestGetRetriesOn429(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":"ok"}`))
	}))
	defer srv.Close()
	var slept []time.Duration
	c := &Client{BaseURL: srv.URL, Sleep: func(d time.Duration) { slept = append(slept, d) },
		Token: func(context.Context, bool) (string, error) { return "t", nil }}
	data, err := c.Get(context.Background(), "x", nil)
	if err != nil || string(data) != `"ok"` || len(slept) != 2 {
		t.Fatalf("data=%s err=%v slept=%v", data, err, slept)
	}
}

// TestClientIsGETOnly guards the read-only promise: the client exposes only
// GET helpers, and they send only GET with no body.
func TestClientIsGETOnly(t *testing.T) {
	typ := reflect.TypeOf(&Client{})
	var methods []string
	for i := 0; i < typ.NumMethod(); i++ {
		methods = append(methods, typ.Method(i).Name)
	}
	if strings.Join(methods, ",") != "Get,GetVersion" {
		t.Fatalf("Client methods %v: only Get and GetVersion are allowed (s247cli is read-only)", methods)
	}
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method)
		if r.ContentLength > 0 || r.Header.Get("Content-Type") != "" {
			t.Errorf("request has a body or content type")
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: func(context.Context, bool) (string, error) { return "t", nil }}
	if _, err := c.Get(context.Background(), "a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetVersion(context.Background(), "b", url.Values{"q": {"1"}}, "2.1"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "GET,GET" {
		t.Errorf("methods sent %v", seen)
	}
}

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccountBodyOmitsEmpty(t *testing.T) {
	raw := Account{Username: "ada", Password: "secret"}.body()
	var fields map[string]string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["username"] != "ada" || fields["password"] != "secret" {
		t.Fatalf("%#v", fields)
	}
	if _, ok := fields["captcha"]; ok {
		t.Fatal("empty captcha should be omitted")
	}
	if _, ok := fields["phone"]; ok {
		t.Fatal("non-phone username should not set phone")
	}
	phoneBody := Account{Username: "18135690127", Captcha: "123456"}.body()
	var phoneFields map[string]string
	if err := json.Unmarshal([]byte(phoneBody), &phoneFields); err != nil {
		t.Fatal(err)
	}
	if phoneFields["phone"] != "18135690127" || phoneFields["captcha"] != "123456" {
		t.Fatalf("%#v", phoneFields)
	}
	if _, ok := phoneFields["password"]; ok {
		t.Fatal("empty password was sent")
	}
	if (Account{}).body() != "" {
		t.Fatal("all empty should produce no body")
	}
}

func TestExtractToken(t *testing.T) {
	got := extractToken(`{"success":true,"result":{"token":"jwt-1","userInfo":{"id":"1"}}}`)
	if got != "jwt-1" {
		t.Fatalf("got %q", got)
	}
}

func TestPerformLoginOmitsEmptyFieldsAndToken(t *testing.T) {
	var body string
	var auth, access string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		access = r.Header.Get("X-Access-Token")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"result":{"token":"from-login"}}`))
	}))
	defer srv.Close()

	result, token := performLogin(srv.URL, Endpoint{Method: "POST", Path: "/sys/login"}, Account{Username: "ada"})
	if !result.OK || token != "from-login" {
		t.Fatalf("result=%+v token=%s", result, token)
	}
	if auth != "" || access != "" {
		t.Fatalf("login carried token auth=%q access=%q", auth, access)
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		t.Fatal(err, body)
	}
	if fields["username"] != "ada" {
		t.Fatalf("%#v", fields)
	}
	if _, ok := fields["password"]; ok {
		t.Fatal("empty password was sent")
	}
	if _, ok := fields["captcha"]; ok {
		t.Fatal("empty captcha was sent")
	}
}

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunTests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Content-Type") != "application/json" || string(body) != `{"a":1}` {
				t.Errorf("request = %s %s", r.Header.Get("Content-Type"), body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("created"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	results := RunTests(srv.URL, "", Account{}, []TestCase{
		{Name: "创建", Method: "POST", Path: "/ok", Body: `{"a":1}`, ExpectStatus: 201},
		{Name: "缺失", Method: "GET", Path: "/missing", ExpectStatus: 200},
	})
	if len(results) != 2 {
		t.Fatalf("%+v", results)
	}
	if !results[0].OK || results[0].Status != 201 || results[0].BodySnippet != "created" {
		t.Fatalf("first %+v", results[0])
	}
	if results[1].OK || results[1].Status != 404 {
		t.Fatalf("second %+v", results[1])
	}
}

func TestRunTestsLogsInBeforeTheRest(t *testing.T) {
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, r.URL.Path)
		if r.URL.Path == "/api/v1/login" {
			_, _ = w.Write([]byte(`{"success":true,"result":{"token":"fresh"}}`))
			return
		}
		if r.Header.Get("X-Access-Token") != "fresh" {
			t.Errorf("token = %s", r.Header.Get("X-Access-Token"))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	results := RunTests(srv.URL, "", Account{}, []TestCase{
		{Name: "列表", Method: "GET", Path: "/api/v1/pets", ExpectStatus: 204},
		{Name: "登录", Method: "POST", Path: "/api/v1/login", Body: `{"phone":"1"}`, ExpectStatus: 200},
	})
	if len(order) != 2 || order[0] != "/api/v1/login" || order[1] != "/api/v1/pets" {
		t.Fatalf("order = %#v", order)
	}
	if len(results) != 2 || !results[0].OK || !results[1].OK {
		t.Fatalf("%+v", results)
	}
}

func TestBusinessCodeOverridesHTTP200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"success":true,"code":200,"message":"","result":{}}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"success":false,"code":500,"message":"you are not a regional agent","result":null}`))
		}
	}))
	defer srv.Close()

	results := RunTests(srv.URL, "", Account{}, []TestCase{
		{Name: "正常列表", Method: "GET", Path: "/ok", ExpectStatus: 200},
		{Name: "越权", Method: "GET", Path: "/denied", ExpectStatus: 200},
	})
	if len(results) != 2 {
		t.Fatalf("%+v", results)
	}
	if !results[0].OK || results[0].Status != 200 {
		t.Fatalf("success %+v", results[0])
	}
	if results[1].OK || results[1].Status != 500 {
		t.Fatalf("failure %+v", results[1])
	}
}

func TestPrepareCaseAttachesToken(t *testing.T) {
	normal := prepareCase(TestCase{Name: "列表-正常请求", Method: "GET", Path: "/api/v1/pets"}, "abc")
	if normal.Headers["X-Access-Token"] != "abc" || normal.Headers["Authorization"] != "Bearer abc" {
		t.Fatalf("normal headers = %#v", normal.Headers)
	}
	anon := prepareCase(TestCase{
		Name:    "列表-未登录",
		Method:  "GET",
		Path:    "/api/v1/pets",
		Headers: map[string]string{"Authorization": "Bearer fake", "X-Access-Token": "fake"},
	}, "abc")
	if len(anon.Headers) != 0 {
		t.Fatalf("anon headers = %#v", anon.Headers)
	}
	login := prepareCase(TestCase{Name: "登录", Method: "POST", Path: "/sys/login"}, "Bearer abc")
	if _, ok := login.Headers["Authorization"]; ok {
		t.Fatalf("login headers = %#v", login.Headers)
	}
}

func TestResolveURLKeepsContextPath(t *testing.T) {
	got, err := resolveURL("http://127.0.0.1:8080/auris/", "/api/v1/user?page=1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://127.0.0.1:8080/auris/api/v1/user?page=1" {
		t.Fatalf("got %s", got)
	}
	got, err = resolveURL("http://127.0.0.1:8080", "/api/v1/user")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://127.0.0.1:8080/api/v1/user" {
		t.Fatalf("got %s", got)
	}
}

func TestResolveURLRejectsFileScheme(t *testing.T) {
	if _, err := resolveURL("file:///tmp", "/x"); err == nil {
		t.Fatal("expected error")
	}
}

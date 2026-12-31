package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func (a Account) any() bool {
	return strings.TrimSpace(a.Username) != "" || strings.TrimSpace(a.Password) != "" || strings.TrimSpace(a.Captcha) != ""
}

func (a Account) body() string {
	fields := map[string]string{}
	if v := strings.TrimSpace(a.Username); v != "" {
		fields["username"] = v
		if looksLikePhone(v) {
			fields["phone"] = v
		}
	}
	if v := strings.TrimSpace(a.Password); v != "" {
		fields["password"] = v
	}
	if v := strings.TrimSpace(a.Captcha); v != "" {
		fields["captcha"] = v
	}
	if len(fields) == 0 {
		return ""
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return string(raw)
}

func looksLikePhone(value string) bool {
	digits := 0
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+', r == '-', r == ' ':
		default:
			return false
		}
	}
	return digits >= 6
}

func serverMessage(raw string) string {
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err == nil {
		if s, ok := root["message"].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	text := strings.TrimSpace(raw)
	if len(text) > 300 {
		text = text[:300]
	}
	return text
}

func isLoginPath(path string) bool {
	p := strings.ToLower(path)
	return strings.Contains(p, "/login") && !strings.Contains(p, "logout")
}

func isRegisterPath(path string) bool {
	p := strings.ToLower(path)
	return strings.Contains(p, "/register") || strings.Contains(p, "/signup")
}

func findLogin(eps []Endpoint) (Endpoint, bool) {
	var found Endpoint
	ok := false
	for _, ep := range eps {
		if !isLoginPath(ep.Path) {
			continue
		}
		if !ok || loginBetter(ep, found) {
			found = ep
			ok = true
		}
	}
	return found, ok
}

func loginBetter(next, cur Endpoint) bool {
	nextPost := strings.EqualFold(next.Method, "POST")
	curPost := strings.EqualFold(cur.Method, "POST")
	if nextPost != curPost {
		return nextPost
	}
	return len(next.Path) < len(cur.Path)
}

func performLogin(baseURL string, ep Endpoint, account Account) (TestResult, string) {
	method := strings.ToUpper(strings.TrimSpace(ep.Method))
	if method == "" || method == "ALL" {
		method = http.MethodPost
	}
	tc := prepareCase(TestCase{
		Name:         "自动登录",
		Method:       method,
		Path:         ep.Path,
		Body:         account.body(),
		ExpectStatus: http.StatusOK,
	}, "")
	result, raw := execute(baseURL, tc, 1<<16)
	token := ""
	if result.Status >= 200 && result.Status < 300 && loginSucceeded(raw) {
		token = extractToken(raw)
		if token == "" {
			result.OK = false
			result.Error = "登录响应里没有 token"
		}
	} else if result.Error == "" {
		result.OK = false
		msg := serverMessage(raw)
		if msg == "" {
			msg = "自动登录失败"
		}
		result.Error = fmt.Sprintf("HTTP %d：%s", result.Status, msg)
	}
	return result, token
}

func execute(baseURL string, tc TestCase, limit int64) (TestResult, string) {
	started := time.Now()
	result := TestResult{
		Name:           tc.Name,
		Method:         tc.Method,
		ExpectStatus:   tc.ExpectStatus,
		RequestBody:    tc.Body,
		RequestHeaders: map[string]string{},
	}
	for key, value := range tc.Headers {
		result.RequestHeaders[key] = value
	}
	target, err := resolveURL(baseURL, tc.Path)
	if err != nil {
		result.Error = err.Error()
		result.DurationMs = time.Since(started).Milliseconds()
		return result, ""
	}
	result.URL = target
	method := strings.ToUpper(strings.TrimSpace(tc.Method))
	if method == "" || method == "ALL" {
		method = http.MethodGet
	}
	var body io.Reader
	if strings.TrimSpace(tc.Body) != "" {
		body = bytes.NewBufferString(tc.Body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		result.Error = err.Error()
		result.DurationMs = time.Since(started).Milliseconds()
		return result, ""
	}
	for k, v := range tc.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("Content-Type") == "" && body != nil && jsonish(tc.Body) {
		req.Header.Set("Content-Type", "application/json")
	}
	result.RequestBody = tc.Body
	result.RequestHeaders = map[string]string{}
	for k, values := range req.Header {
		if len(values) > 0 {
			result.RequestHeaders[k] = values[0]
		}
	}
	resp, err := (&http.Client{Timeout: requestTimeout}).Do(req)
	result.DurationMs = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = err.Error()
		return result, ""
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	result.Status = resp.StatusCode
	result.ResponseBody = string(raw)
	snippet := raw
	if len(snippet) > maxResponseSnippet {
		snippet = snippet[:maxResponseSnippet]
	}
	result.BodySnippet = string(snippet)
	if tc.ExpectStatus == 0 {
		result.OK = resp.StatusCode >= 200 && resp.StatusCode < 300
	} else {
		result.OK = resp.StatusCode == tc.ExpectStatus
	}
	return result, string(raw)
}

func loginSucceeded(raw string) bool {
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return true
	}
	switch v := root["success"].(type) {
	case bool:
		return v
	default:
		return true
	}
}

func extractToken(raw string) string {
	var root any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return ""
	}
	return findToken(root)
}

func findToken(v any) string {
	obj, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"token", "accessToken", "access_token"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	for _, child := range obj {
		if s := findToken(child); s != "" {
			return s
		}
	}
	return ""
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxResponseSnippet = 800
	maxResponseBody    = 16 << 10
	requestTimeout     = 20 * time.Second
)

// RunTests executes HTTP cases against baseURL. One failure does not stop the rest.
// A login case that returns a token is used by the cases that follow it.
func RunTests(baseURL, token string, account Account, cases []TestCase) []TestResult {
	results, _ := runCases(baseURL, token, account, cases, nil)
	return results
}

func runCases(baseURL, token string, account Account, cases []TestCase, emit func(TestResult, string)) ([]TestResult, string) {
	results := make([]TestResult, 0, len(cases))
	client := &http.Client{Timeout: requestTimeout}
	active := token
	for _, tc := range prioritizeLogin(cases) {
		result := runOne(client, baseURL, prepareCase(withAccount(tc, account), active))
		if got := tokenFromLoginCase(tc, result); got != "" {
			active = got
		}
		results = append(results, result)
		if emit != nil {
			emit(result, active)
		}
	}
	return results, active
}

func prioritizeLogin(cases []TestCase) []TestCase {
	first := make([]TestCase, 0, len(cases))
	rest := make([]TestCase, 0, len(cases))
	for _, tc := range cases {
		if isLoginPath(tc.Path) {
			first = append(first, tc)
			continue
		}
		rest = append(rest, tc)
	}
	return append(first, rest...)
}

func tokenFromLoginCase(tc TestCase, result TestResult) string {
	if !isLoginPath(tc.Path) {
		return ""
	}
	raw := result.ResponseBody
	if raw == "" {
		raw = result.BodySnippet
	}
	if result.Status < 200 || result.Status >= 300 || !loginSucceeded(raw) {
		return ""
	}
	return extractToken(raw)
}

func withAccount(tc TestCase, account Account) TestCase {
	if !isLoginPath(tc.Path) && !isRegisterPath(tc.Path) {
		return tc
	}
	if body := account.body(); body != "" {
		tc.Body = body
	}
	return tc
}

func prepareCase(tc TestCase, token string) TestCase {
	headers := map[string]string{}
	for k, v := range tc.Headers {
		headers[k] = v
	}
	tc.Headers = headers
	if skipToken(tc) {
		removeAuthHeaders(headers)
		return tc
	}
	raw := normalizeToken(token)
	if raw == "" {
		return tc
	}
	headers["X-Access-Token"] = raw
	headers["Authorization"] = "Bearer " + raw
	return tc
}

func skipToken(tc TestCase) bool {
	text := strings.ToLower(tc.Name + " " + tc.Path)
	for _, word := range []string{"未登录", "无token", "无 token", "缺少token", "不带token", "未授权", "no token", "without token", "unauthorized"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	path := strings.ToLower(tc.Path)
	for _, part := range []string{"/login", "/register", "/captcha", "/randomimage"} {
		if strings.Contains(path, part) {
			return true
		}
	}
	return false
}

func removeAuthHeaders(headers map[string]string) {
	for key := range headers {
		switch strings.ToLower(key) {
		case "authorization", "x-access-token", "x-token", "token":
			delete(headers, key)
		}
	}
}

func normalizeToken(token string) string {
	token = strings.TrimSpace(token)
	token = strings.TrimPrefix(token, "Bearer ")
	token = strings.TrimPrefix(token, "bearer ")
	return strings.TrimSpace(token)
}

func runOne(client *http.Client, baseURL string, tc TestCase) TestResult {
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
		return result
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
		return result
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
	resp, err := client.Do(req)
	result.DurationMs = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	result.Status = resp.StatusCode
	result.ResponseBody = string(raw)
	snippet := raw
	if len(snippet) > maxResponseSnippet {
		snippet = snippet[:maxResponseSnippet]
	}
	result.BodySnippet = string(snippet)
	judgeResult(&result, resp.StatusCode, result.ResponseBody)
	return result
}

// judgeResult uses the JSON code and success fields when the service keeps HTTP 200 for business errors.
func judgeResult(result *TestResult, httpStatus int, raw string) {
	result.Status = httpStatus
	code, hasCode, success, hasSuccess := bodyStatus(raw)
	businessFail := (hasSuccess && !success) || (hasCode && !successBusinessCode(code))
	expect := result.ExpectStatus
	switch {
	case !hasCode && !hasSuccess:
		if expect == 0 {
			result.OK = httpStatus >= 200 && httpStatus < 300
		} else {
			result.OK = httpStatus == expect
		}
	case expect >= 400:
		codeHit := hasCode && code == expect
		result.OK = (httpStatus == expect || codeHit) && businessFail
	default:
		result.OK = !businessFail && httpStatus >= 200 && httpStatus < 300
		if expect != 0 && expect != httpStatus && !(hasCode && successBusinessCode(code) && successBusinessCode(expect)) {
			result.OK = false
		}
	}
	if businessFail && hasCode && !successBusinessCode(code) {
		result.Status = code
	}
	if result.OK || result.Error != "" {
		return
	}
	actual := result.Status
	shownExpect := expect
	if shownExpect == 0 {
		shownExpect = 200
	}
	if hasCode && code != httpStatus {
		result.Error = fmt.Sprintf("期望 %d，实际 %d（HTTP %d）", shownExpect, actual, httpStatus)
	} else {
		result.Error = fmt.Sprintf("期望 %d，实际 %d", shownExpect, actual)
	}
	if msg := serverMessage(raw); msg != "" && !strings.Contains(result.Error, msg) {
		result.Error += "：" + msg
	}
}

func successBusinessCode(code int) bool {
	return code == 0 || code == 200
}

func bodyStatus(raw string) (code int, hasCode bool, success bool, hasSuccess bool) {
	var root map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &root); err != nil {
		return 0, false, false, false
	}
	if v, ok := root["success"].(bool); ok {
		success = v
		hasSuccess = true
	}
	if c, ok := asInt(root["code"]); ok {
		code = c
		hasCode = true
	}
	return code, hasCode, success, hasSuccess
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil
	default:
		return 0, false
	}
}

func resolveURL(baseURL, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("用例缺少路径")
	}
	if strings.Contains(path, "://") {
		u, err := url.Parse(path)
		if err != nil {
			return "", err
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("只允许 http 或 https")
		}
		return u.String(), nil
	}
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("请填写被测服务地址")
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("被测服务地址无效: %w", err)
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return "", fmt.Errorf("被测服务只允许 http 或 https")
	}
	ref, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	// A path that starts with / would replace the base path. Keep a prefix such as /auris.
	route := ref.Path
	if route == "" {
		route = "/"
	}
	if !strings.HasPrefix(route, "/") {
		route = "/" + route
	}
	base.Path = strings.TrimRight(base.Path, "/") + route
	base.RawQuery = ref.RawQuery
	base.Fragment = ref.Fragment
	return base.String(), nil
}

func jsonish(body string) bool {
	trim := strings.TrimSpace(body)
	return strings.HasPrefix(trim, "{") || strings.HasPrefix(trim, "[")
}

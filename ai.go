package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const aiSystemPrompt = `你是接口请求设计助手。根据用户给出的接口清单，为每个接口生成可直接执行的 HTTP 请求。
只输出一个 JSON 数组，不要输出 Markdown，不要解释。
数组元素字段：
- name: 请求名称。不要出现「测试」
- method: HTTP 方法
- path: 路径，以 / 开头
- headers: 字符串到字符串的对象。不要编写 Authorization、X-Access-Token 或任何虚构 token，工具会在发起请求时填入
- body: 请求体字符串。GET 用空字符串；JSON 请求体请输出 JSON 字符串
- expectStatus: 期望的结果码。服务若用 HTTP 200 包裹业务结果，以 JSON 里的 code 为准：正常请求写 200；边界请求写接口真正返回的业务码，例如未登录 401、参数不合法 400，不要因为 HTTP 是 200 就写 200
每个接口最多 2 条：一条正常请求，一条边界请求。
正常请求的参数完整且符合接口要求，name 以「正常」开头。字段值以清单中的字段名、类型、说明和示例为准。说明里给出的示例直接使用。没有示例时，按字段含义填写真实格式的数据。不要使用测试、test、foo、xxx、示例、123456 这类占位。
边界请求使用缺少必填、非法、为空或不带 token 的参数，name 以「边界」开头，并写明缺了什么或哪里不合法。边界请求的取值里也不要写「测试」。
正常请求的 name 不要写成未登录。只有故意不带 token 的边界请求，name 里要写明「未登录」或「无 token」。
登录、注册、验证码接口按未登录处理。不要发明清单之外的路径。
字段名必须与清单里给出的名字完全一致，包括大小写。不要改成同义词，也不要补充清单里没有的字段。清单写了未解析到字段时，不要猜测字段名。name、body、headers 里都不要出现「测试」。`

// Complete calls an OpenAI-compatible chat endpoint and streams text deltas.
func Complete(ctx context.Context, provider Provider, system, user string, onDelta func(string)) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/")
	model := strings.TrimSpace(provider.Model)
	if base == "" || model == "" {
		return "", fmt.Errorf("请先填写模型接口地址和模型名称")
	}
	if strings.TrimSpace(system) == "" {
		system = aiSystemPrompt
	}
	payload := map[string]any{
		"model":       model,
		"stream":      true,
		"temperature": 0.2,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if key := strings.TrimSpace(provider.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接模型失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return "", fmt.Errorf("模型接口返回 %s: %s", resp.Status, msg)
	}
	return readChatStream(resp.Body, onDelta)
}

func readChatStream(r io.Reader, onDelta func(string)) (string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
	var full strings.Builder
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		piece, errMsg, err := deltaFromChunk(data)
		if err != nil {
			continue
		}
		if errMsg != "" {
			return full.String(), fmt.Errorf("%s", errMsg)
		}
		if piece == "" {
			continue
		}
		full.WriteString(piece)
		if onDelta != nil {
			onDelta(piece)
		}
	}
	if err := sc.Err(); err != nil {
		return full.String(), err
	}
	return full.String(), nil
}

func deltaFromChunk(data string) (string, string, error) {
	var chunk struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return "", "", err
	}
	if chunk.Error != nil && chunk.Error.Message != "" {
		return "", chunk.Error.Message, nil
	}
	if len(chunk.Choices) == 0 {
		return "", "", nil
	}
	if chunk.Choices[0].Delta.Content != "" {
		return chunk.Choices[0].Delta.Content, "", nil
	}
	return chunk.Choices[0].Message.Content, "", nil
}

type rawCase struct {
	Name         string            `json:"name"`
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Headers      map[string]string `json:"headers"`
	Body         json.RawMessage   `json:"body"`
	ExpectStatus int               `json:"expectStatus"`
}

// ExtractCases pulls a JSON test-case array out of a model response.
func ExtractCases(text string) ([]TestCase, error) {
	payload := sliceJSON(text, '[', ']')
	if payload == "" {
		if obj := sliceJSON(text, '{', '}'); obj != "" {
			var wrapped struct {
				Cases []rawCase `json:"cases"`
			}
			if err := json.Unmarshal([]byte(obj), &wrapped); err == nil && len(wrapped.Cases) > 0 {
				return normalizeCases(wrapped.Cases), nil
			}
		}
		return nil, fmt.Errorf("模型没有返回 JSON 用例")
	}
	var raws []rawCase
	if err := json.Unmarshal([]byte(payload), &raws); err != nil {
		return nil, fmt.Errorf("用例 JSON 无法解析: %w", err)
	}
	if len(raws) == 0 {
		return nil, fmt.Errorf("模型返回了空用例")
	}
	cases := normalizeCases(raws)
	if len(cases) == 0 {
		return nil, fmt.Errorf("模型返回了空用例")
	}
	return cases, nil
}

func sliceJSON(text string, open, close byte) string {
	start := strings.IndexByte(text, open)
	end := strings.LastIndexByte(text, close)
	if start < 0 || end <= start {
		return ""
	}
	return text[start : end+1]
}

func normalizeCases(raws []rawCase) []TestCase {
	out := make([]TestCase, 0, len(raws))
	for i, raw := range raws {
		method := strings.ToUpper(strings.TrimSpace(raw.Method))
		if method == "" {
			method = "GET"
		}
		path := strings.TrimSpace(raw.Path)
		if path == "" {
			continue
		}
		if !strings.HasPrefix(path, "/") && !strings.Contains(path, "://") {
			path = "/" + path
		}
		status := raw.ExpectStatus
		if status == 0 {
			status = 200
		}
		name := strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw.Name), "测试", "")), " ")
		if name == "" {
			name = fmt.Sprintf("%s %s", method, path)
		}
		headers := raw.Headers
		if headers == nil {
			headers = map[string]string{}
		}
		out = append(out, TestCase{
			ID:           fmt.Sprintf("case-%d", i+1),
			Name:         name,
			Method:       method,
			Path:         path,
			Headers:      headers,
			Body:         rawBodyString(raw.Body),
			ExpectStatus: status,
		})
	}
	return out
}

func rawBodyString(raw json.RawMessage) string {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 || bytes.Equal(trim, []byte("null")) {
		return ""
	}
	var asString string
	if err := json.Unmarshal(trim, &asString); err == nil {
		return asString
	}
	return string(trim)
}

func casePrompt(root string, eps []Endpoint) string {
	types := indexJavaTypes(root, typeNamesFor(root, eps))
	var b strings.Builder
	b.WriteString("请为下面的接口生成可执行请求。请求字段名必须使用每条下面列出的名字，不能替换成别的名字。字段值以说明和示例为准，按真实数据填写，不要带「测试」。\n")
	for _, ep := range eps {
		fmt.Fprintf(&b, "- %s %s | %s | %s:%d\n", ep.Method, ep.Path, ep.Summary, ep.Source, ep.Line)
		if fields := requestFields(root, ep, types); fields != "" {
			b.WriteString(fields)
		}
	}
	return b.String()
}

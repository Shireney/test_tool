package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const (
	maxScanFiles    = 8000
	maxEndpoints    = 5000
	maxSourceBytes  = 1 << 20
	maxOpenAPIBytes = 4 << 20
)

var skipDirs = map[string]bool{
	".git": true, ".idea": true, ".svn": true, ".hg": true, ".testtool": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"bin": true, "out": true, ".gradle": true, "__pycache__": true,
}

var httpMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "DELETE": true, "PATCH": true,
	"HEAD": true, "OPTIONS": true, "ALL": true,
}

var quotedRe = regexp.MustCompile(`"([^"]*)"`)
var requestMethodRe = regexp.MustCompile(`RequestMethod\.([A-Z]+)`)
var attrRe = regexp.MustCompile(`(?i)\b(produces|consumes|headers|params|name|method)\s*=\s*(\{[^}]*\}|"[^"]*"|[^,\)]+)`)
var goRouteRe = regexp.MustCompile(`\.(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\(\s*"([^"]+)"`)
var goHandleRe = regexp.MustCompile(`\.HandleFunc\(\s*"([^"]+)"`)
var jsRouteRe = regexp.MustCompile(`\.(get|post|put|delete|patch|head|options)\(\s*['"]([^'"]+)['"]`)
var pyDecoRe = regexp.MustCompile(`(?m)^[ \t]*@[\w.]+\.(get|post|put|delete|patch|head|options)\(\s*['"]([^'"]+)['"]`)
var pyRouteRe = regexp.MustCompile(`(?m)^[ \t]*@[\w.]+\.route\(\s*['"]([^'"]+)['"]([^)]*)\)`)
var pyMethodsRe = regexp.MustCompile(`['"]([A-Za-z]+)['"]`)
var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*`)
var callNameRe = regexp.MustCompile(`(\w+)\s*\(`)
var keywords = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true,
	"return": true, "new": true, "throw": true, "fun": true,
}

type annotationHit struct {
	kind  string
	index int
	body  string
	end   int
	name  string
}

// Scan walks root and collects HTTP interfaces from OpenAPI documents and source annotations.
func Scan(root string) (ScanResult, error) {
	info, err := os.Stat(root)
	if err != nil {
		return ScanResult{}, fmt.Errorf("无法读取目录: %w", err)
	}
	if !info.IsDir() {
		return ScanResult{}, fmt.Errorf("不是目录: %s", root)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return ScanResult{}, err
	}

	result := ScanResult{Root: root, Endpoints: []Endpoint{}, Warnings: []string{}}
	seen := map[string]bool{}

	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			result.Warnings = append(result.Warnings, walkErr.Error())
			return nil
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if result.ScannedFiles >= maxScanFiles || len(result.Endpoints) >= maxEndpoints {
			return io.EOF
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".java", ".kt", ".go", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".py", ".json", ".yaml", ".yml":
		default:
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		found, files, warn := scanFile(path, rel)
		result.ScannedFiles += files
		if warn != "" {
			result.Warnings = append(result.Warnings, warn)
		}
		for _, ep := range found {
			if seen[ep.ID] {
				continue
			}
			seen[ep.ID] = true
			result.Endpoints = append(result.Endpoints, ep)
			if len(result.Endpoints) >= maxEndpoints {
				result.Warnings = append(result.Warnings, fmt.Sprintf("接口数量达到上限 %d，已停止继续收集", maxEndpoints))
				return io.EOF
			}
		}
		return nil
	})
	if err != nil && err != io.EOF {
		return result, err
	}
	if len(result.Endpoints) == 0 {
		result.Warnings = append(result.Warnings, "未识别到接口。当前支持 OpenAPI/Swagger、Spring 注解、Go 路由、Express 风格路由和 FastAPI/Flask 装饰器。")
	}
	return result, nil
}

func scanFile(path, rel string) ([]Endpoint, int, string) {
	ext := strings.ToLower(filepath.Ext(path))
	limit := maxSourceBytes
	if ext == ".json" || ext == ".yaml" || ext == ".yml" {
		limit = maxOpenAPIBytes
	}
	data, err := readLimited(path, limit)
	if err != nil {
		return nil, 0, rel + ": " + err.Error()
	}
	text := string(data)
	switch ext {
	case ".java", ".kt":
		return scanSpring(rel, text), 1, ""
	case ".go":
		return scanGo(rel, text), 1, ""
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
		return scanJS(rel, text), 1, ""
	case ".py":
		return scanPython(rel, text), 1, ""
	case ".json", ".yaml", ".yml":
		if !looksLikeOpenAPI(text) && !openAPIName(filepath.Base(path)) {
			return nil, 0, ""
		}
		eps, err := scanOpenAPI(rel, data)
		if err != nil {
			if openAPIName(filepath.Base(path)) || looksLikeOpenAPI(text) {
				return nil, 1, rel + ": " + err.Error()
			}
			return nil, 0, ""
		}
		return eps, 1, ""
	default:
		return nil, 0, ""
	}
}

func readLimited(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > int64(limit) {
		return nil, fmt.Errorf("文件超过 %d 字节，已跳过", limit)
	}
	return io.ReadAll(io.LimitReader(f, int64(limit)+1))
}

func openAPIName(name string) bool {
	n := strings.ToLower(name)
	return n == "openapi.json" || n == "openapi.yaml" || n == "openapi.yml" ||
		n == "swagger.json" || n == "swagger.yaml" || n == "swagger.yml"
}

func looksLikeOpenAPI(text string) bool {
	head := text
	if len(head) > 4000 {
		head = head[:4000]
	}
	lower := strings.ToLower(head)
	return strings.Contains(lower, "openapi:") || strings.Contains(lower, "\"openapi\"") ||
		strings.Contains(lower, "swagger:") || strings.Contains(lower, "\"swagger\"")
}

func scanOpenAPI(rel string, data []byte) ([]Endpoint, error) {
	var root map[string]any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	paths, _ := root["paths"].(map[string]any)
	if paths == nil {
		return nil, fmt.Errorf("没有 paths")
	}
	var out []Endpoint
	for path, item := range paths {
		ops, _ := item.(map[string]any)
		if ops == nil {
			continue
		}
		p := normalizeRoute(fmt.Sprint(path))
		for method, op := range ops {
			m := strings.ToUpper(method)
			if !httpMethods[m] || m == "ALL" {
				continue
			}
			summary := ""
			if body, ok := op.(map[string]any); ok {
				if s, ok := body["summary"].(string); ok {
					summary = s
				} else if s, ok := body["operationId"].(string); ok {
					summary = s
				}
			}
			out = append(out, makeEndpoint(m, p, summary, rel, 1, "openapi"))
		}
	}
	return out, nil
}

func scanGo(rel, text string) []Endpoint {
	var out []Endpoint
	for _, m := range goRouteRe.FindAllStringSubmatchIndex(text, -1) {
		method := text[m[2]:m[3]]
		path := text[m[4]:m[5]]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		out = append(out, makeEndpoint(method, path, "", rel, lineOf(text, m[0]), "go"))
	}
	for _, m := range goHandleRe.FindAllStringSubmatchIndex(text, -1) {
		path := text[m[2]:m[3]]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		out = append(out, makeEndpoint("ALL", path, "HandleFunc", rel, lineOf(text, m[0]), "go"))
	}
	return out
}

func scanJS(rel, text string) []Endpoint {
	var out []Endpoint
	for _, m := range jsRouteRe.FindAllStringSubmatchIndex(text, -1) {
		path := text[m[4]:m[5]]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		method := strings.ToUpper(text[m[2]:m[3]])
		out = append(out, makeEndpoint(method, path, "", rel, lineOf(text, m[0]), "node"))
	}
	return out
}

func scanPython(rel, text string) []Endpoint {
	var out []Endpoint
	for _, m := range pyDecoRe.FindAllStringSubmatchIndex(text, -1) {
		path := text[m[4]:m[5]]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		method := strings.ToUpper(text[m[2]:m[3]])
		out = append(out, makeEndpoint(method, path, "", rel, lineOf(text, m[0]), "python"))
	}
	for _, m := range pyRouteRe.FindAllStringSubmatchIndex(text, -1) {
		path := text[m[2]:m[3]]
		if !strings.HasPrefix(path, "/") {
			continue
		}
		methods := []string{"GET"}
		if m[4] >= 0 {
			found := pyMethodsRe.FindAllStringSubmatch(text[m[4]:m[5]], -1)
			if len(found) > 0 {
				methods = methods[:0]
				for _, f := range found {
					methods = append(methods, strings.ToUpper(f[1]))
				}
			}
		}
		line := lineOf(text, m[0])
		for _, method := range methods {
			if !httpMethods[method] || method == "ALL" {
				continue
			}
			out = append(out, makeEndpoint(method, path, "", rel, line, "python"))
		}
	}
	return out
}

func scanSpring(rel, text string) []Endpoint {
	hits := findSpringHits(text)
	classPaths := []string{""}
	var staged []string
	className := ""
	var out []Endpoint
	for _, hit := range hits {
		switch hit.kind {
		case "class", "interface":
			if len(staged) > 0 {
				classPaths = staged
			} else {
				classPaths = []string{""}
			}
			staged = nil
			className = hit.name
		case "request-class":
			staged = append(staged, mappingPaths(hit.body)...)
		default:
			methods := mappingMethods(hit.kind, hit.body)
			paths := mappingPaths(hit.body)
			summaryName := methodNameAfter(text, hit.end)
			summary := summaryName
			if className != "" && summaryName != "" {
				summary = className + "." + summaryName
			}
			if name := apiNameBefore(text, hit.index); name != "" {
				summary = name
			}
			for _, base := range classPaths {
				for _, method := range methods {
					for _, p := range paths {
						out = append(out, makeEndpoint(method, joinRoute(base, p), summary, rel, lineOf(text, hit.index), "spring"))
					}
				}
			}
		}
	}
	return out
}

func findSpringHits(content string) []annotationHit {
	var hits []annotationHit
	n := len(content)
	inLine, inBlock, inStr := false, false, false
	for i := 0; i < n; i++ {
		c := content[i]
		if inLine {
			if c == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if c == '*' && i+1 < n && content[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inStr {
			if c == '\\' && i+1 < n {
				i++
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '/' && i+1 < n && content[i+1] == '/' {
			inLine = true
			i++
			continue
		}
		if c == '/' && i+1 < n && content[i+1] == '*' {
			inBlock = true
			i++
			continue
		}
		if c == '"' {
			inStr = true
			continue
		}
		if c == '@' {
			kind := identAt(content, i+1)
			switch kind {
			case "GetMapping", "PostMapping", "PutMapping", "DeleteMapping", "PatchMapping", "RequestMapping":
				body, end := annotationBody(content, i)
				hitKind := strings.TrimSuffix(kind, "Mapping")
				if kind == "RequestMapping" && nextDeclKind(content, end) == "type" {
					hitKind = "request-class"
				}
				hits = append(hits, annotationHit{kind: hitKind, index: i, body: body, end: end})
				if end > i {
					i = end - 1
				}
			}
			continue
		}
		if isIdentStart(content, i) {
			word := identAt(content, i)
			if word == "class" || word == "interface" {
				name := ""
				rest := strings.TrimLeftFunc(content[i+len(word):], unicode.IsSpace)
				if m := identRe.FindString(rest); m != "" {
					name = m
				}
				hits = append(hits, annotationHit{kind: word, index: i, name: name, end: i + len(word)})
				i += len(word) - 1
			}
		}
	}
	return hits
}

func identAt(content string, i int) string {
	j := i
	for j < len(content) {
		r := rune(content[j])
		if j == i {
			if !unicode.IsLetter(r) && content[j] != '_' {
				break
			}
		} else if !unicode.IsLetter(r) && !unicode.IsDigit(r) && content[j] != '_' {
			break
		}
		j++
	}
	return content[i:j]
}

func isIdentStart(content string, i int) bool {
	if i > 0 {
		prev := rune(content[i-1])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
			return false
		}
	}
	return i < len(content) && (unicode.IsLetter(rune(content[i])) || content[i] == '_')
}

func annotationBody(content string, at int) (string, int) {
	i := at
	for i < len(content) && content[i] != '(' && content[i] != '\n' {
		i++
	}
	if i >= len(content) || content[i] != '(' {
		return "", i
	}
	depth := 0
	start := i
	for ; i < len(content); i++ {
		switch content[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return content[start+1 : i], i + 1
			}
		case '"':
			i++
			for i < len(content) && content[i] != '"' {
				if content[i] == '\\' && i+1 < len(content) {
					i++
				}
				i++
			}
		}
	}
	return content[start+1:], len(content)
}

func nextDeclKind(content string, pos int) string {
	i := pos
	n := len(content)
	modifiers := map[string]bool{
		"public": true, "private": true, "protected": true, "static": true,
		"final": true, "abstract": true, "sealed": true, "open": true,
		"data": true, "inner": true, "default": true, "synchronized": true,
		"native": true, "strictfp": true, "suspend": true, "internal": true,
		"override": true, "inline": true,
	}
	for i < n {
		if content[i] == ' ' || content[i] == '\t' || content[i] == '\n' || content[i] == '\r' {
			i++
			continue
		}
		if strings.HasPrefix(content[i:], "//") {
			for i < n && content[i] != '\n' {
				i++
			}
			continue
		}
		if strings.HasPrefix(content[i:], "/*") {
			if end := strings.Index(content[i+2:], "*/"); end >= 0 {
				i = i + 2 + end + 2
				continue
			}
			return "method"
		}
		if content[i] == '@' {
			_, end := annotationBody(content, i)
			if end <= i {
				return "method"
			}
			i = end
			continue
		}
		word := identAt(content, i)
		if word == "class" || word == "interface" || word == "enum" {
			return "type"
		}
		if modifiers[word] {
			i += len(word)
			continue
		}
		return "method"
	}
	return "method"
}

func mappingMethods(kind, body string) []string {
	if kind != "Request" {
		return []string{strings.ToUpper(kind)}
	}
	found := requestMethodRe.FindAllStringSubmatch(body, -1)
	if len(found) == 0 {
		return []string{"ALL"}
	}
	out := make([]string, 0, len(found))
	seen := map[string]bool{}
	for _, f := range found {
		m := f[1]
		if httpMethods[m] && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return []string{"ALL"}
	}
	return out
}

func mappingPaths(body string) []string {
	if strings.TrimSpace(body) == "" {
		return []string{""}
	}
	cleaned := attrRe.ReplaceAllString(body, "")
	matches := quotedRe.FindAllStringSubmatch(cleaned, -1)
	if len(matches) == 0 {
		return []string{""}
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

func apiNameBefore(content string, at int) string {
	start := at - 2500
	if start < 0 {
		start = 0
	}
	window := content[start:at]
	cut := 0
	if i := strings.LastIndex(window, "}"); i >= 0 {
		cut = i + 1
	}
	if i := strings.LastIndex(window, "{"); i+1 > cut {
		cut = i + 1
	}
	region := window[cut:]
	if name := annotationAPIName(region); name != "" {
		return name
	}
	return javadocName(region)
}

func annotationAPIName(region string) string {
	last := ""
	for _, ann := range []string{"Operation", "ApiOperation"} {
		idx := 0
		for idx < len(region) {
			j := strings.Index(region[idx:], "@"+ann)
			if j < 0 {
				break
			}
			at := idx + j
			body, end := annotationBody(region, at)
			if end <= at {
				break
			}
			if name := quotedAttr(body, "summary", "value", "notes"); name != "" {
				last = name
			}
			idx = end
		}
		if last != "" {
			return last
		}
	}
	return last
}

func quotedAttr(body string, keys ...string) string {
	for _, key := range keys {
		re := regexp.MustCompile(`(?s)\b` + key + `\s*=\s*"((?:\\.|[^"\\])*)"`)
		m := re.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		value := strings.TrimSpace(m[1])
		value = strings.ReplaceAll(value, `\"`, `"`)
		if value != "" {
			return value
		}
	}
	return ""
}

func javadocName(region string) string {
	start := strings.LastIndex(region, "/**")
	if start < 0 {
		return ""
	}
	end := strings.Index(region[start:], "*/")
	if end < 0 {
		return ""
	}
	var lines []string
	for _, line := range strings.Split(region[start+3:start+end], "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*"))
		if line == "" || strings.HasPrefix(line, "@") {
			continue
		}
		lines = append(lines, line)
		if strings.Contains(line, "。") || strings.HasSuffix(line, ".") {
			break
		}
	}
	text := strings.TrimSpace(strings.Join(lines, ""))
	runes := []rune(text)
	if len(runes) > 80 {
		text = string(runes[:80])
	}
	return text
}

func methodNameAfter(content string, pos int) string {
	rest := content[pos:]
	if len(rest) > 800 {
		rest = rest[:800]
	}
	for _, line := range strings.Split(rest, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "@") || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
			continue
		}
		if strings.HasPrefix(t, "fun ") {
			t = strings.TrimSpace(strings.TrimPrefix(t, "fun "))
		}
		m := callNameRe.FindStringSubmatch(t)
		if m == nil || keywords[m[1]] {
			continue
		}
		return m[1]
	}
	return ""
}

func joinRoute(base, sub string) string {
	base = strings.TrimSpace(base)
	sub = strings.TrimSpace(sub)
	if base == "" {
		return normalizeRoute(sub)
	}
	if sub == "" {
		return normalizeRoute(base)
	}
	return normalizeRoute(strings.TrimRight(base, "/") + "/" + strings.TrimLeft(sub, "/"))
}

func normalizeRoute(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func makeEndpoint(method, path, summary, source string, line int, kind string) Endpoint {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = normalizeRoute(path)
	id := method + " " + path + " " + source + ":" + fmt.Sprint(line)
	return Endpoint{
		ID: id, Method: method, Path: path, Summary: summary,
		Source: source, Line: line, Kind: kind,
	}
}

func lineOf(content string, idx int) int {
	if idx < 0 {
		return 1
	}
	if idx > len(content) {
		idx = len(content)
	}
	return bytes.Count([]byte(content[:idx]), []byte("\n")) + 1
}

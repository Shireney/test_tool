package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	paramAnnRe  = regexp.MustCompile(`@(RequestBody|RequestParam|PathVariable|RequestHeader|ModelAttribute)\s*(\((?:[^()"]|"(?:\\.|[^"\\])*")*\))?\s+([\w.]+(?:\s*<[^;{]+>)?)\s+(\w+)`)
	fieldLineRe = regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|transient|volatile)\s+)+([\w.<>,?\s]+?)\s+(\w+)\s*;`)
	simpleTypes = map[string]bool{
		"String": true, "Integer": true, "int": true, "Long": true, "long": true,
		"Boolean": true, "boolean": true, "Double": true, "double": true,
		"Float": true, "float": true, "Short": true, "short": true,
		"Byte": true, "byte": true, "BigDecimal": true, "Date": true,
		"LocalDate": true, "LocalDateTime": true, "MultipartFile": true,
	}
	skipParams = map[string]bool{
		"HttpServletRequest": true, "HttpServletResponse": true,
		"Model": true, "BindingResult": true, "Errors": true,
	}
)

func typeNamesFor(root string, eps []Endpoint) map[string]bool {
	names := map[string]bool{}
	for _, ep := range eps {
		for _, name := range typeNamesIn(methodWindow(readProjectFile(root, ep.Source), ep.Line)) {
			names[name] = true
		}
	}
	return names
}

func indexJavaTypes(root string, names map[string]bool) map[string]string {
	found := map[string]string{}
	if root == "" || len(names) == 0 {
		return found
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if len(found) == len(names) {
			return filepath.SkipAll
		}
		base := strings.TrimSuffix(d.Name(), ".java")
		if base == d.Name() || !names[base] || found[base] != "" {
			return nil
		}
		found[base] = path
		return nil
	})
	return found
}

func requestFields(root string, ep Endpoint, types map[string]string) string {
	window := methodWindow(readProjectFile(root, ep.Source), ep.Line)
	if strings.TrimSpace(window) == "" {
		return "  未从源码解析到请求字段。不要猜测字段名。\n"
	}
	var lines []string
	for _, m := range paramAnnRe.FindAllStringSubmatch(window, -1) {
		ann, body, typ, javaName := m[1], strings.Trim(m[2], "()"), simpleName(m[3]), m[4]
		if skipParams[javaName] || skipParams[simpleName(typ)] {
			continue
		}
		switch ann {
		case "RequestBody", "ModelAttribute":
			loc := "请求体"
			if ann == "ModelAttribute" {
				loc = "查询参数"
			}
			lines = append(lines, classFields(types[simpleName(typ)], loc)...)
		default:
			name := queryName(body, javaName)
			required := !strings.Contains(strings.ReplaceAll(body, " ", ""), "required=false")
			lines = append(lines, formatField(paramLoc(ann), name, simpleName(typ), "", required))
		}
	}
	if len(lines) == 0 {
		return "  未从源码解析到请求字段。不要猜测字段名。\n"
	}
	return "  字段:\n" + strings.Join(lines, "")
}

func classFields(path, loc string) []string {
	text := readAbs(path)
	if text == "" {
		return nil
	}
	raw := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var notes []string
	var out []string
	for _, line := range raw {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "@") || trim == "" {
			if strings.HasPrefix(trim, "@") {
				notes = append(notes, trim)
			}
			continue
		}
		m := fieldLineRe.FindStringSubmatch(line)
		lineNotes := notes
		notes = nil
		if m == nil {
			continue
		}
		typ, name := strings.TrimSpace(m[1]), m[2]
		if name == "serialVersionUID" || strings.Contains(line, " static ") {
			continue
		}
		if jsonName := jsonFieldName(lineNotes); jsonName != "" {
			name = jsonName
		}
		out = append(out, formatField(loc, name, simpleName(typ), schemaNote(lineNotes), fieldRequired(lineNotes)))
	}
	return out
}

func formatField(loc, name, typ, note string, required bool) string {
	flag := "可选"
	if required {
		flag = "必填"
	}
	text := "    - " + loc + " " + name + " (" + typ + "，" + flag + ")"
	if note != "" {
		text += " " + note
	}
	return text + "\n"
}

func queryName(body, javaName string) string {
	if name := quotedAttr(body, "name", "value"); name != "" {
		return name
	}
	if m := regexp.MustCompile(`^\s*"([^"]+)"`).FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return javaName
}

func paramLoc(ann string) string {
	switch ann {
	case "PathVariable":
		return "路径参数"
	case "RequestHeader":
		return "请求头"
	default:
		return "查询参数"
	}
}

func jsonFieldName(notes []string) string {
	for _, note := range notes {
		if !strings.Contains(note, "JsonProperty") {
			continue
		}
		if name := quotedAttr(note, "value"); name != "" {
			return name
		}
		if m := regexp.MustCompile(`"([^"]+)"`).FindStringSubmatch(note); m != nil {
			return m[1]
		}
	}
	return ""
}

func schemaNote(notes []string) string {
	var parts []string
	for _, note := range notes {
		if !strings.Contains(note, "Schema") && !strings.Contains(note, "ApiModelProperty") {
			continue
		}
		if text := quotedAttr(note, "description", "value"); text != "" {
			parts = append(parts, text)
		}
		if example := quotedAttr(note, "example"); example != "" {
			parts = append(parts, "示例 "+example)
		}
	}
	return strings.Join(parts, "，")
}

func fieldRequired(notes []string) bool {
	joined := strings.Join(notes, " ")
	if strings.Contains(joined, "RequiredMode.REQUIRED") || strings.Contains(joined, "required = true") || strings.Contains(joined, "required=true") {
		return true
	}
	for _, mark := range []string{"@NotNull", "@NotBlank", "@NotEmpty"} {
		if strings.Contains(joined, mark) {
			return true
		}
	}
	return false
}

func typeNamesIn(window string) []string {
	var names []string
	for _, m := range paramAnnRe.FindAllStringSubmatch(window, -1) {
		if m[1] == "RequestBody" || m[1] == "ModelAttribute" {
			name := simpleName(m[3])
			if !simpleTypes[name] && !skipParams[name] {
				names = append(names, name)
			}
		}
	}
	return names
}

func simpleName(typ string) string {
	typ = strings.TrimSpace(typ)
	if i := strings.Index(typ, "<"); i >= 0 {
		inner := strings.Trim(typ[i+1:], ">")
		if strings.Contains(inner, ",") {
			parts := strings.Split(inner, ",")
			inner = parts[len(parts)-1]
		}
		typ = inner
	}
	typ = strings.TrimSpace(typ)
	if i := strings.LastIndex(typ, "."); i >= 0 {
		typ = typ[i+1:]
	}
	return typ
}

func methodWindow(text string, line int) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	start := line - 1
	if start < 0 {
		start = 0
	}
	if start >= len(lines) {
		return ""
	}
	var b strings.Builder
	for i := start; i < len(lines) && i < start+30; i++ {
		b.WriteString(lines[i])
		b.WriteByte('\n')
		if strings.Contains(lines[i], "{") {
			break
		}
	}
	return b.String()
}

func readProjectFile(root, rel string) string {
	if root == "" || rel == "" {
		return ""
	}
	return readAbs(filepath.Join(root, filepath.FromSlash(rel)))
}

func readAbs(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxSourceBytes {
		return ""
	}
	return string(data)
}

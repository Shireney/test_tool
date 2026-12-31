package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func readSourceSnippet(root string, ep Endpoint) string {
	if strings.TrimSpace(ep.Source) == "" {
		return ""
	}
	path := filepath.Join(root, filepath.FromSlash(ep.Source))
	data, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	start := ep.Line - 12
	if start < 1 {
		start = 1
	}
	end := ep.Line + 35
	if end > len(lines) {
		end = len(lines)
	}
	if start > len(lines) {
		return ""
	}
	var b strings.Builder
	for i := start; i <= end; i++ {
		fmt.Fprintf(&b, "%4d | %s\n", i, lines[i-1])
	}
	return strings.TrimRight(b.String(), "\n")
}

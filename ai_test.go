package main

import (
	"strings"
	"testing"
)

func TestReadChatStream(t *testing.T) {
	stream := strings.NewReader("" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"name\\\"\"}}]}\n" +
		"\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\":1}\"}}]}\n" +
		"data: [DONE]\n")
	var parts []string
	full, err := readChatStream(stream, func(delta string) {
		parts = append(parts, delta)
	})
	if err != nil {
		t.Fatal(err)
	}
	if full != `{"name":1}` {
		t.Fatalf("full = %q", full)
	}
	if strings.Join(parts, "") != full {
		t.Fatalf("deltas = %q", parts)
	}
}

func TestExtractCasesFromFenceAndObjectBody(t *testing.T) {
	text := "```json\n[{\"name\":\"创建\",\"method\":\"post\",\"path\":\"api/users\",\"headers\":{},\"body\":{\"id\":1},\"expectStatus\":201}]\n```"
	cases, err := ExtractCases(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 {
		t.Fatalf("len = %d", len(cases))
	}
	got := cases[0]
	if got.Method != "POST" || got.Path != "/api/users" || got.ExpectStatus != 201 {
		t.Fatalf("%+v", got)
	}
	if got.Body != `{"id":1}` {
		t.Fatalf("body = %s", got.Body)
	}
}

func TestExtractWrappedCases(t *testing.T) {
	text := `说明 {"cases":[{"name":"列表","method":"GET","path":"/pets","expectStatus":200}]}`
	cases, err := ExtractCases(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || cases[0].Path != "/pets" {
		t.Fatalf("%+v", cases)
	}
}

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestFieldsUseSourceNames(t *testing.T) {
	root := t.TempDir()
	controller := filepath.Join(root, "AppLoginController.java")
	param := filepath.Join(root, "param", "AppLoginParam.java")
	mustWrite(t, controller, `
public class AppLoginController {
	@PostMapping("/login")
	public Result login(@RequestBody AppLoginParam param) {
		return null;
	}

	@GetMapping("/consent/detail")
	public Result detail(@RequestParam(name = "token") String token) {
		return null;
	}
}
`)
	mustWrite(t, param, `
public class AppLoginParam {
	@Schema(description = "国际区号，如 +86，可空默认 +86")
	private String countryCode;

	@Schema(description = "手机号（不含区号）", example = "18135690127", requiredMode = Schema.RequiredMode.REQUIRED)
	private String phone;

	@Schema(description = "短信验证码", requiredMode = Schema.RequiredMode.REQUIRED)
	private String captcha;
}
`)
	eps := []Endpoint{
		{Method: "POST", Path: "/api/v1/login", Summary: "手机号验证码登录", Source: "AppLoginController.java", Line: 3},
		{Method: "GET", Path: "/api/v1/emergency/consent/detail", Summary: "同意页详情", Source: "AppLoginController.java", Line: 8},
	}
	prompt := casePrompt(root, eps)
	for _, name := range []string{"phone", "captcha", "countryCode", "token"} {
		if !strings.Contains(prompt, name) {
			t.Fatalf("prompt missing %s\n%s", name, prompt)
		}
	}
	if strings.Contains(prompt, "username") {
		t.Fatalf("invented username\n%s", prompt)
	}
	if !strings.Contains(prompt, "示例 18135690127") {
		t.Fatalf("prompt missing field example\n%s", prompt)
	}
	if strings.Contains(prompt, "测试用例") {
		t.Fatalf("prompt still says 测试用例\n%s", prompt)
	}
}

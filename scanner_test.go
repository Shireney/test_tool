package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanSpringGoJSPythonAndOpenAPI(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src", "UserController.java"), `
package demo;
@RestController
@RequestMapping("/api/users")
public class UserController {
    @GetMapping("/{id}")
    public User get(@PathVariable Long id) { return null; }

    @PostMapping
    public void create() {}

    @RequestMapping(value = "/search", method = RequestMethod.GET, produces = "application/json")
    public List search() { return null; }
}
`)
	mustWrite(t, filepath.Join(root, "routes", "main.go"), `
package routes
func mount(r *gin.Engine) {
    r.GET("/health", nil)
    r.POST("/login", nil)
}
`)
	mustWrite(t, filepath.Join(root, "web", "api.ts"), `
app.get("/widgets", handler)
router.delete("/widgets/:id", handler)
`)
	mustWrite(t, filepath.Join(root, "py", "app.py"), `
@app.get("/items")
def list_items():
    pass

@app.route("/legacy", methods=["POST"])
def legacy():
    pass
`)
	mustWrite(t, filepath.Join(root, "spec", "openapi.yaml"), `
openapi: 3.0.0
paths:
  /pets:
    get:
      summary: List pets
`)

	result, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"GET /api/users/{id}":   false,
		"POST /api/users":       false,
		"GET /api/users/search": false,
		"GET /health":           false,
		"POST /login":           false,
		"GET /widgets":          false,
		"DELETE /widgets/:id":   false,
		"GET /items":            false,
		"POST /legacy":          false,
		"GET /pets":             false,
	}
	for _, ep := range result.Endpoints {
		key := ep.Method + " " + ep.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("missing %s\nfound: %+v", key, result.Endpoints)
		}
	}
	if result.Endpoints[0].Kind == "" {
		t.Fatal("kind not set")
	}
}

func TestClassMappingDoesNotSwallowProduces(t *testing.T) {
	eps := scanSpring("UserController.java", `
@RequestMapping(path = "/v1", produces = "application/json")
public class UserController {
    @GetMapping("/ping")
    public String ping() { return "ok"; }
}
`)
	if len(eps) != 1 {
		t.Fatalf("got %#v", eps)
	}
	if eps[0].Path != "/v1/ping" || eps[0].Method != "GET" || eps[0].Summary != "UserController.ping" {
		t.Fatalf("got %#v", eps[0])
	}
}

func TestSpringUsesOperationThenComment(t *testing.T) {
	eps := scanSpring("AppEmergencyContactController.java", `
/** 类说明，不应当成接口名。 */
@Tag(name = "App紧急求助联系人")
@RequestMapping("/api/v1/emergency")
public class AppEmergencyContactController {
	/**
	 * 添加紧急联系人，返回可分享的同意 H5 链接。
	 */
	@Operation(summary = "添加紧急求助联系人")
	@PostMapping("/contact/add")
	public Result add() { return null; }

	/**
	 * H5 同意页详情：返回姓名与手机号。
	 */
	@GetMapping("/consent/detail")
	public Result detail() { return null; }
}
`)
	if len(eps) != 2 {
		t.Fatalf("got %#v", eps)
	}
	if eps[0].Summary != "添加紧急求助联系人" {
		t.Fatalf("operation name = %q", eps[0].Summary)
	}
	if eps[1].Summary != "H5 同意页详情：返回姓名与手机号。" {
		t.Fatalf("comment name = %q", eps[1].Summary)
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

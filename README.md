# TestTool (TT)

选择一个项目目录并扫描 HTTP 接口。模型使用 OpenAI 兼容接口，本地和云端可以切换，回复按流式显示。生成的用例会发到被测服务；服务地址上的路径前缀会保留。

## 运行

```powershell
wails3 dev
```

## 扫描范围

- OpenAPI / Swagger（`openapi.yaml`、`swagger.json`，或内容里带 openapi/swagger 字段的文件）
- Spring `@GetMapping`、`@PostMapping`、`@RequestMapping` 等
- Go 的 `GET/POST/...` 和 `HandleFunc`
- Express 风格的 `.get("/path")`
- FastAPI / Flask 装饰器

模型配置保存在系统用户配置目录的 `TestTool/settings.json`。

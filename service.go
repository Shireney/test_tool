package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const maxPromptEndpoints = 40

// AppService is the desktop API used by the TestTool window.
type AppService struct {
	mu       sync.Mutex
	settings Settings
	scan     ScanResult
	hasScan  bool
	cancel   context.CancelFunc
}

func (s *AppService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	s.settings = loadSettings()
	return nil
}

// SelectProject opens a directory picker and remembers the choice.
func (s *AppService) SelectProject() (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("应用尚未就绪")
	}
	path, err := app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("选择项目目录").
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	s.mu.Lock()
	s.settings.LastProject = path
	settings := s.settings
	s.mu.Unlock()
	if err := saveSettings(settings); err != nil {
		return path, err
	}
	return path, nil
}

// ScanProject scans a directory for HTTP interfaces.
func (s *AppService) ScanProject(dir string) (ScanResult, error) {
	if dir == "" {
		return ScanResult{}, errors.New("请先选择项目目录")
	}
	result, err := Scan(dir)
	if err != nil {
		return ScanResult{}, err
	}
	if result.Endpoints == nil {
		result.Endpoints = []Endpoint{}
	}
	if result.Warnings == nil {
		result.Warnings = []string{}
	}
	s.mu.Lock()
	s.scan = result
	s.hasScan = true
	s.settings.LastProject = result.Root
	settings := s.settings
	s.mu.Unlock()
	_ = saveSettings(settings)
	return result, nil
}

// GetSettings returns the saved local and cloud model settings.
func (s *AppService) GetSettings() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.Mode == "" {
		s.settings = loadSettings()
	}
	return s.settings, nil
}

// SaveSettings stores local and cloud model settings.
func (s *AppService) SaveSettings(in Settings) error {
	if in.Mode != "cloud" {
		in.Mode = "local"
	}
	s.mu.Lock()
	if in.LastProject == "" {
		in.LastProject = s.settings.LastProject
	}
	s.settings = in
	s.mu.Unlock()
	return saveSettings(in)
}

// GenerateTestCases asks the active model for HTTP cases and streams the reply.
// DescribeEndpoint returns the interface summary and the surrounding source.
func (s *AppService) DescribeEndpoint(id string) (EndpointDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasScan {
		return EndpointDoc{}, errors.New("请先扫描接口")
	}
	for _, ep := range s.scan.Endpoints {
		if ep.ID != id {
			continue
		}
		return EndpointDoc{
			Method:  ep.Method,
			Path:    ep.Path,
			Summary: ep.Summary,
			Source:  ep.Source,
			Line:    ep.Line,
			Kind:    ep.Kind,
			Detail:  readSourceSnippet(s.scan.Root, ep),
		}, nil
	}
	return EndpointDoc{}, errors.New("找不到这个接口")
}

// DefaultPrompt returns the built-in system prompt for generating test cases.
func (s *AppService) DefaultPrompt() string {
	return aiSystemPrompt
}

func (s *AppService) GenerateTestCases(ids []string, systemPrompt string) ([]TestCase, error) {
	s.mu.Lock()
	if !s.hasScan {
		s.mu.Unlock()
		return nil, errors.New("请先扫描接口")
	}
	selected := selectEndpoints(s.scan.Endpoints, ids)
	root := s.scan.Root
	provider := s.settings.Active()
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	defer cancel()

	if len(selected) == 0 {
		return nil, errors.New("没有可生成用例的接口")
	}
	truncated := false
	if len(selected) > maxPromptEndpoints {
		selected = selected[:maxPromptEndpoints]
		truncated = true
	}
	prompt := casePrompt(root, selected)
	if truncated {
		prompt += fmt.Sprintf("\n只处理了前 %d 个接口。\n", maxPromptEndpoints)
	}

	text, err := Complete(ctx, provider, systemPrompt, prompt, func(delta string) {
		if app := application.Get(); app != nil {
			app.Event.Emit("ai:delta", delta)
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, errors.New("已停止生成")
		}
		return nil, err
	}
	cases, err := ExtractCases(text)
	if err != nil {
		return nil, err
	}
	if app := application.Get(); app != nil {
		app.Event.Emit("ai:done", fmt.Sprintf("已生成 %d 条用例", len(cases)))
	}
	return cases, nil
}

// StopGenerate cancels the in-flight model request.
func (s *AppService) StopGenerate() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RunTestCases sends the cases to the service under test.
func (s *AppService) RunTestCases(baseURL string, token string, account Account, cases []TestCase) (RunOutput, error) {
	if len(cases) == 0 {
		return RunOutput{}, errors.New("没有可执行的用例")
	}
	s.mu.Lock()
	eps := append([]Endpoint(nil), s.scan.Endpoints...)
	s.mu.Unlock()

	active := token
	announced := ""
	var results []TestResult
	emit := func(result TestResult, next string) {
		results = append(results, result)
		emitResult(result)
		if next != "" && next != token && next != announced {
			announced = next
			active = next
			emitToken(next)
		}
	}
	if account.any() {
		if ep, ok := findLogin(eps); ok {
			loginResult, got := performLogin(baseURL, ep, account)
			if got != "" {
				active = got
			}
			emit(loginResult, active)
		} else {
			emit(TestResult{Name: "自动登录", Error: "扫描结果里没有登录接口"}, active)
		}
	}
	_, active = runCases(baseURL, active, account, cases, emit)
	tokenOut := ""
	if active != "" && active != token {
		tokenOut = active
	}
	return RunOutput{Results: results, Token: tokenOut}, nil
}

func emitResult(result TestResult) {
	if app := application.Get(); app != nil {
		app.Event.Emit("test:result", result)
	}
}

func emitToken(token string) {
	if app := application.Get(); app != nil {
		app.Event.Emit("test:token", token)
	}
}

// SaveReport writes a generated test report through a save dialog.
func (s *AppService) SaveReport(content string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return "", errors.New("没有可保存的报告")
	}
	app := application.Get()
	if app == nil {
		return "", errors.New("应用尚未就绪")
	}
	dialog := app.Dialog.SaveFile()
	dialog.SetOptions(&application.SaveFileDialogOptions{
		Title:    "保存测试报告",
		Filename: "测试报告.md",
		Filters: []application.FileFilter{{
			DisplayName: "Markdown",
			Pattern:     "*.md",
		}},
	})
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	if !strings.HasSuffix(strings.ToLower(path), ".md") {
		path += ".md"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func selectEndpoints(all []Endpoint, ids []string) []Endpoint {
	if len(ids) == 0 {
		out := make([]Endpoint, len(all))
		copy(out, all)
		return out
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []Endpoint
	for _, ep := range all {
		if want[ep.ID] {
			out = append(out, ep)
		}
	}
	return out
}

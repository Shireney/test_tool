package main

// Endpoint is one HTTP interface discovered in a project.
type Endpoint struct {
	ID      string `json:"id"`
	Method  string `json:"method"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
	Line    int    `json:"line"`
	Kind    string `json:"kind"`
}

// ScanResult is the outcome of walking a project directory.
type ScanResult struct {
	Root         string     `json:"root"`
	ScannedFiles int        `json:"scannedFiles"`
	Endpoints    []Endpoint `json:"endpoints"`
	Warnings     []string   `json:"warnings"`
}

// Provider is an OpenAI-compatible chat endpoint, local or cloud.
type Provider struct {
	BaseURL string `json:"baseURL"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
}

// Settings persists the active AI mode and the last project.
type Settings struct {
	Mode        string   `json:"mode"`
	Local       Provider `json:"local"`
	Cloud       Provider `json:"cloud"`
	TestBaseURL string   `json:"testBaseURL"`
	Token       string   `json:"token"`
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	Captcha     string   `json:"captcha"`
	LastProject string   `json:"lastProject"`
}

func defaultSettings() Settings {
	return Settings{
		Mode: "local",
		Local: Provider{
			BaseURL: "http://127.0.0.1:11434/v1",
			Model:   "qwen2.5-coder",
		},
		Cloud: Provider{
			BaseURL: "https://api.openai.com/v1",
			Model:   "gpt-4o-mini",
		},
		TestBaseURL: "http://127.0.0.1:8080",
	}
}

func (s Settings) Active() Provider {
	if s.Mode == "cloud" {
		return s.Cloud
	}
	return s.Local
}

// Account is the login form. Empty fields are omitted from the request body.
type Account struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Captcha  string `json:"captcha"`
}

// RunOutput is a test batch, plus a token obtained from automatic login.
type RunOutput struct {
	Results []TestResult `json:"results"`
	Token   string       `json:"token"`
}

// TestCase is one HTTP request the AI or the user wants to execute.
type TestCase struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Headers      map[string]string `json:"headers"`
	Body         string            `json:"body"`
	ExpectStatus int               `json:"expectStatus"`
}

// EndpointDoc is the detail shown when an interface is opened.
type EndpointDoc struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
	Source  string `json:"source"`
	Line    int    `json:"line"`
	Kind    string `json:"kind"`
	Detail  string `json:"detail"`
}

// TestResult is the outcome of executing one test case.
type TestResult struct {
	Name           string            `json:"name"`
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	ExpectStatus   int               `json:"expectStatus"`
	Status         int               `json:"status"`
	OK             bool              `json:"ok"`
	DurationMs     int64             `json:"durationMs"`
	Error          string            `json:"error"`
	RequestHeaders map[string]string `json:"requestHeaders"`
	RequestBody    string            `json:"requestBody"`
	BodySnippet    string            `json:"bodySnippet"`
	ResponseBody   string            `json:"responseBody"`
}

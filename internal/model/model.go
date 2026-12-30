// Package model defines the FireGate definition format v1 types.
package model

type Workspace struct {
	Version      int                       `yaml:"version" json:"version"`
	Name         string                    `yaml:"name" json:"name"`
	Defaults     Defaults                  `yaml:"defaults,omitempty" json:"defaults,omitempty"`
	Environments map[string]map[string]any `yaml:"environments,omitempty" json:"environments,omitempty"`
	Variables    map[string]any            `yaml:"variables,omitempty" json:"variables,omitempty"`
	Dir          string                    `yaml:"-" json:"dir,omitempty"`
	Suites       []*Suite                  `yaml:"-" json:"suites,omitempty"`
}

type Defaults struct {
	TimeoutMs int               `yaml:"timeoutMs,omitempty" json:"timeoutMs,omitempty"`
	Headers   map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
}

type Suite struct {
	Version   int            `yaml:"version" json:"version"`
	Name      string         `yaml:"name" json:"name"`
	Tags      []string       `yaml:"tags,omitempty" json:"tags,omitempty"`
	Variables map[string]any `yaml:"variables,omitempty" json:"variables,omitempty"`
	Defaults  *StepDefaults  `yaml:"defaults,omitempty" json:"defaults,omitempty"`
	Setup     []Scenario     `yaml:"setup,omitempty" json:"setup,omitempty"`
	Teardown  []Scenario     `yaml:"teardown,omitempty" json:"teardown,omitempty"`
	Scenarios []Scenario     `yaml:"scenarios" json:"scenarios"`
	File      string         `yaml:"-" json:"file,omitempty"` // path relative to workspace
}

type StepDefaults struct {
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Auth    *Auth             `yaml:"auth,omitempty" json:"auth,omitempty"`
	Retry   *Retry            `yaml:"retry,omitempty" json:"retry,omitempty"`
}

type Scenario struct {
	Name              string         `yaml:"name" json:"name"`
	Tags              []string       `yaml:"tags,omitempty" json:"tags,omitempty"`
	Variables         map[string]any `yaml:"variables,omitempty" json:"variables,omitempty"`
	Data              *DataRef       `yaml:"data,omitempty" json:"data,omitempty"`
	ContinueOnFailure bool           `yaml:"continueOnFailure,omitempty" json:"continueOnFailure,omitempty"`
	Steps             []Step         `yaml:"steps" json:"steps"`
}

type DataRef struct {
	File string           `yaml:"file" json:"file"`
	Rows []map[string]any `yaml:"rows,omitempty" json:"rows,omitempty"`
}

type Step struct {
	Name     string            `yaml:"name" json:"name"`
	Request  Request           `yaml:"request" json:"request"`
	Expect   *Expect           `yaml:"expect,omitempty" json:"expect,omitempty"`
	Extract  map[string]string `yaml:"extract,omitempty" json:"extract,omitempty"`
	Retry    *Retry            `yaml:"retry,omitempty" json:"retry,omitempty"`
	Poll     *Poll             `yaml:"poll,omitempty" json:"poll,omitempty"`
	Paginate *Paginate         `yaml:"paginate,omitempty" json:"paginate,omitempty"`
	Cleanup  bool              `yaml:"cleanup,omitempty" json:"cleanup,omitempty"`
	Skip     bool              `yaml:"skip,omitempty" json:"skip,omitempty"`
}

type Request struct {
	Method          string            `yaml:"method" json:"method"`
	URL             string            `yaml:"url" json:"url"`
	Headers         map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Query           map[string]any    `yaml:"query,omitempty" json:"query,omitempty"`
	Body            any               `yaml:"body,omitempty" json:"body,omitempty"`
	BodyForm        map[string]any    `yaml:"bodyForm,omitempty" json:"bodyForm,omitempty"`
	BodyMultipart   *Multipart        `yaml:"bodyMultipart,omitempty" json:"bodyMultipart,omitempty"`
	BodyRaw         *string           `yaml:"bodyRaw,omitempty" json:"bodyRaw,omitempty"`
	BodyFile        string            `yaml:"bodyFile,omitempty" json:"bodyFile,omitempty"`
	Auth            *Auth             `yaml:"auth,omitempty" json:"auth,omitempty"`
	TimeoutMs       int               `yaml:"timeoutMs,omitempty" json:"timeoutMs,omitempty"`
	FollowRedirects *bool             `yaml:"followRedirects,omitempty" json:"followRedirects,omitempty"`
}

type Multipart struct {
	Fields map[string]any    `yaml:"fields,omitempty" json:"fields,omitempty"`
	Files  map[string]string `yaml:"files,omitempty" json:"files,omitempty"`
}

type Auth struct {
	Type         string `yaml:"type" json:"type"` // bearer|apiKey|basic|oauth2ClientCredentials
	Token        string `yaml:"token,omitempty" json:"token,omitempty"`
	Header       string `yaml:"header,omitempty" json:"header,omitempty"`
	Value        string `yaml:"value,omitempty" json:"value,omitempty"`
	Username     string `yaml:"username,omitempty" json:"username,omitempty"`
	Password     string `yaml:"password,omitempty" json:"password,omitempty"`
	TokenURL     string `yaml:"tokenUrl,omitempty" json:"tokenUrl,omitempty"`
	ClientID     string `yaml:"clientId,omitempty" json:"clientId,omitempty"`
	ClientSecret string `yaml:"clientSecret,omitempty" json:"clientSecret,omitempty"`
	Scope        string `yaml:"scope,omitempty" json:"scope,omitempty"`
}

type Expect struct {
	Status        any            `yaml:"status,omitempty" json:"status,omitempty"`
	Schema        string         `yaml:"schema,omitempty" json:"schema,omitempty"`
	MaxDurationMs int            `yaml:"maxDurationMs,omitempty" json:"maxDurationMs,omitempty"`
	Headers       []HeaderAssert `yaml:"headers,omitempty" json:"headers,omitempty"`
	Cookies       []HeaderAssert `yaml:"cookies,omitempty" json:"cookies,omitempty"`
	BodyContains  string         `yaml:"bodyContains,omitempty" json:"bodyContains,omitempty"`
	JSON          []JSONAssert   `yaml:"json,omitempty" json:"json,omitempty"`
}

type HeaderAssert struct {
	Name     string `yaml:"name" json:"name"`
	Equals   any    `yaml:"equals,omitempty" json:"equals,omitempty"`
	Contains string `yaml:"contains,omitempty" json:"contains,omitempty"`
	Matches  string `yaml:"matches,omitempty" json:"matches,omitempty"`
	Exists   *bool  `yaml:"exists,omitempty" json:"exists,omitempty"`
	Absent   bool   `yaml:"absent,omitempty" json:"absent,omitempty"`
}

type JSONAssert struct {
	Path        string      `yaml:"path" json:"path"`
	Equals      any         `yaml:"equals,omitempty" json:"equals,omitempty"`
	NotEquals   any         `yaml:"notEquals,omitempty" json:"notEquals,omitempty"`
	Contains    any         `yaml:"contains,omitempty" json:"contains,omitempty"`
	Matches     string      `yaml:"matches,omitempty" json:"matches,omitempty"`
	Type        string      `yaml:"type,omitempty" json:"type,omitempty"`
	Exists      *bool       `yaml:"exists,omitempty" json:"exists,omitempty"`
	Absent      bool        `yaml:"absent,omitempty" json:"absent,omitempty"`
	GreaterThan any         `yaml:"greaterThan,omitempty" json:"greaterThan,omitempty"`
	LessThan    any         `yaml:"lessThan,omitempty" json:"lessThan,omitempty"`
	Count       *int        `yaml:"count,omitempty" json:"count,omitempty"`
	Each        *JSONAssert `yaml:"each,omitempty" json:"each,omitempty"`
}

type Retry struct {
	Attempts int   `yaml:"attempts" json:"attempts"`
	OnStatus []int `yaml:"onStatus,omitempty" json:"onStatus,omitempty"`
	DelayMs  int   `yaml:"delayMs,omitempty" json:"delayMs,omitempty"`
}

type Poll struct {
	TimeoutMs  int `yaml:"timeoutMs" json:"timeoutMs"`
	IntervalMs int `yaml:"intervalMs" json:"intervalMs"`
}

type Paginate struct {
	NextPath  string `yaml:"nextPath" json:"nextPath"`
	ItemsPath string `yaml:"itemsPath" json:"itemsPath"`
	MaxPages  int    `yaml:"maxPages,omitempty" json:"maxPages,omitempty"`
}

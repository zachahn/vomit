package config

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zachahn/vomit/internal/llm"
)

//go:embed session.md
var sessionPrompt string

//go:embed rewrite-pr.md
var rewritePRPrompt string

//go:embed rewrite-title.md
var rewriteTitlePrompt string

const ModelFileName = "model.json"

type Prompt struct {
	Name     string
	Embedded string
}

var (
	SessionPrompt = Prompt{Name: "session", Embedded: sessionPrompt}

	RewritePRPrompt = Prompt{Name: "rewrite-pr", Embedded: rewritePRPrompt}

	RewriteTitlePrompt = Prompt{Name: "rewrite-title", Embedded: rewriteTitlePrompt}
)

func Prompts() []Prompt {
	return []Prompt{SessionPrompt, RewritePRPrompt, RewriteTitlePrompt}
}

func (p Prompt) FileName() string { return p.Name + ".md" }

func (p Prompt) Path() (string, error) { return pathTo(p.FileName()) }

func (p Prompt) Read() (string, string) {
	path, err := p.Path()
	if err != nil {
		return p.Embedded, "embedded"
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return p.Embedded, "embedded"
	}
	if strings.TrimSpace(string(body)) == "" {
		return p.Embedded, "embedded"
	}
	return string(body), path
}

func (p Prompt) Write(force bool) (string, error) {
	return write(p.FileName(), []byte(p.Embedded), 0o644, force)
}

type Model struct {
	BaseURL string `json:"base_url"`

	Name string `json:"model"`

	AuthHeader string `json:"auth_header,omitempty"`

	AuthToken string `json:"auth_token,omitempty"`
}

const ModelFamily = "gpt-oss"

func PickModel(names []string, current string) string {
	if len(names) == 0 {
		return current
	}
	for _, name := range names {
		if name == current {
			return current
		}
	}
	for _, name := range names {
		if strings.Contains(strings.ToLower(name), ModelFamily) {
			return name
		}
	}
	return ""
}

var ErrUnset = errors.New("no server configured")

func (m Model) Validate() error {
	var missing []string
	if m.BaseURL == "" {
		missing = append(missing, "base_url")
	}
	if m.Name == "" {
		missing = append(missing, "model")
	}
	if len(missing) == 0 {
		return nil
	}
	where, err := ModelPath()
	if err != nil {
		where = ModelFileName
	}
	return fmt.Errorf("%w: %s missing from %s, run: vomit init",
		ErrUnset, strings.Join(missing, " and "), where)
}

func Dir() (string, error) {
	if base := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "vomit"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no XDG_CONFIG_HOME and no home directory: %w", err)
	}
	return filepath.Join(home, ".config", "vomit"), nil
}

func pathTo(name string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

func ModelPath() (string, error) { return pathTo(ModelFileName) }

func LoadModel() (Model, string, error) {
	var m Model
	source := "unset"

	path, err := ModelPath()
	if err != nil {
		return m, source, err
	}
	body, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return m, source, err
	default:
		var fromFile Model
		if err := json.Unmarshal(body, &fromFile); err != nil {
			return m, source, fmt.Errorf("%s: %w", path, err)
		}
		m = merge(m, fromFile)
		source = path
	}

	m.BaseURL = NormalizeURL(m.BaseURL)
	m.AuthToken = expand(m.AuthToken)
	return m, source, nil
}

func Apply(base, over Model) Model { return merge(base, over) }

func merge(base, over Model) Model {
	if over.BaseURL != "" {
		base.BaseURL = over.BaseURL
	}
	if over.Name != "" {
		base.Name = over.Name
	}
	if over.AuthHeader != "" {
		base.AuthHeader = over.AuthHeader
	}
	if over.AuthToken != "" {
		base.AuthToken = over.AuthToken
	}
	return base
}

func (m Model) Client() *llm.Client {
	return &llm.Client{
		BaseURL: NormalizeURL(m.BaseURL),
		Model:   m.Name,
		Header:  m.AuthHeader,
		Token:   expand(m.AuthToken),
	}
}

func NormalizeURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	s = strings.TrimRight(s, "/")
	return strings.TrimSuffix(s, "/v1")
}

func expand(s string) string {
	if !strings.Contains(s, "$") {
		return s
	}
	return os.Expand(s, os.Getenv)
}

var ErrExists = errors.New("file already exists")

func WriteModel(m Model, force bool) (string, error) {
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	return write(ModelFileName, append(body, '\n'), 0o600, force)
}

func write(name string, body []byte, mode os.FileMode, force bool) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	path := filepath.Join(dir, name)
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	fh, err := os.OpenFile(path, flags, mode)
	if os.IsExist(err) {
		return "", fmt.Errorf("%w: %s", ErrExists, path)
	}
	if err != nil {
		return "", err
	}
	_, err = fh.Write(body)
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

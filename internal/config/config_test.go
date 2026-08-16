package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testModel() Model {
	return Model{BaseURL: "http://127.0.0.1:11434", Name: "gpt-oss:20b"}
}

func xdg(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	return filepath.Join(base, "vomit")
}

func TestWriteModelLeavesThePromptAlone(t *testing.T) {
	dir := xdg(t)

	path, err := WriteModel(testModel(), false)
	if err != nil {
		t.Fatalf("WriteModel: %v", err)
	}
	if want := filepath.Join(dir, ModelFileName); path != want {
		t.Errorf("wrote %s, want %s", path, want)
	}
	if _, err := os.Stat(filepath.Join(dir, PromptFileName)); !os.IsNotExist(err) {
		t.Errorf("%s: %v, want no prompt file", PromptFileName, err)
	}
}

func TestWritePromptLeavesTheEndpointAlone(t *testing.T) {
	dir := xdg(t)

	path, err := WritePrompt(false)
	if err != nil {
		t.Fatalf("WritePrompt: %v", err)
	}
	if want := filepath.Join(dir, PromptFileName); path != want {
		t.Errorf("wrote %s, want %s", path, want)
	}
	if body, _ := os.ReadFile(path); string(body) != EmbeddedPrompt() {
		t.Error("the file is not the embedded prompt")
	}
	if _, err := os.Stat(filepath.Join(dir, ModelFileName)); !os.IsNotExist(err) {
		t.Errorf("%s: %v, want no model file", ModelFileName, err)
	}
}

func TestWritePromptRefusesOverwrite(t *testing.T) {
	dir := xdg(t)

	prompt := filepath.Join(dir, PromptFileName)
	if _, err := WritePrompt(false); err != nil {
		t.Fatalf("first WritePrompt: %v", err)
	}
	if err := os.WriteFile(prompt, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	path, err := WritePrompt(false)
	if !errors.Is(err, ErrExists) {
		t.Fatalf("second WritePrompt: %v, want ErrExists", err)
	}
	if path != "" {
		t.Errorf("wrote %s, want nothing", path)
	}
	if body, _ := os.ReadFile(prompt); string(body) != "mine" {
		t.Error("WritePrompt overwrote the file without force")
	}

	if _, err := WritePrompt(true); err != nil {
		t.Fatalf("forced WritePrompt: %v", err)
	}
	if body, _ := os.ReadFile(prompt); string(body) != EmbeddedPrompt() {
		t.Error("forced WritePrompt did not restore the embedded prompt")
	}
}

func TestWriteModelRefusesOverwrite(t *testing.T) {
	dir := xdg(t)

	if _, err := WriteModel(testModel(), false); err != nil {
		t.Fatalf("first WriteModel: %v", err)
	}

	m := Apply(testModel(), Model{BaseURL: "http://elsewhere:9000"})
	if _, err := WriteModel(m, false); !errors.Is(err, ErrExists) {
		t.Fatalf("second WriteModel: %v, want ErrExists", err)
	}

	if _, err := WriteModel(m, true); err != nil {
		t.Fatalf("forced WriteModel: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ModelFileName))
	if err != nil {
		t.Fatal(err)
	}
	var got Model
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "http://elsewhere:9000" {
		t.Errorf("base_url = %q, want the new endpoint", got.BaseURL)
	}
}

func TestDirIgnoresARelativeConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "cfg")

	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".config", "vomit"); dir != want {
		t.Errorf("Dir = %q, want the home directory instead of a relative path", dir)
	}
}

func TestTheConfigDirectoryIsNotWorldReadable(t *testing.T) {
	dir := xdg(t)

	if _, err := WriteModel(testModel(), false); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{
		dir:                               0o700,
		filepath.Join(dir, ModelFileName): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != want {
			t.Errorf("%s mode is %o, want %o", filepath.Base(path), perm, want)
		}
	}
}

func TestLoadModelWithoutAFileIsEmpty(t *testing.T) {
	xdg(t)

	m, source, err := LoadModel()
	if err != nil {
		t.Fatalf("LoadModel: %v", err)
	}
	if m != (Model{}) {
		t.Errorf("model = %+v, want nothing guessed", m)
	}
	if source != "unset" {
		t.Errorf("source = %q", source)
	}
	if err := m.Validate(); !errors.Is(err, ErrUnset) {
		t.Errorf("Validate = %v, want ErrUnset", err)
	}
}

func TestValidateNamesWhatIsMissing(t *testing.T) {
	xdg(t)

	if err := testModel().Validate(); err != nil {
		t.Errorf("a filled in model: %v", err)
	}
	for _, tc := range []struct {
		m    Model
		want string
	}{
		{Model{Name: "gpt-oss:20b"}, "base_url"},
		{Model{BaseURL: "http://127.0.0.1:11434"}, "model"},
	} {
		err := tc.m.Validate()
		if !errors.Is(err, ErrUnset) {
			t.Fatalf("Validate(%+v) = %v, want ErrUnset", tc.m, err)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Validate(%+v) = %q, want it to name %s", tc.m, err, tc.want)
		}
		if !strings.Contains(err.Error(), "vomit init") {
			t.Errorf("Validate(%+v) = %q, want it to point at init", tc.m, err)
		}
	}
}

func TestLoadModelKeepsAPartialFilePartial(t *testing.T) {
	dir := xdg(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"model":"qwen3.5:9b-mlx"}`
	if err := os.WriteFile(filepath.Join(dir, ModelFileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	m, source, err := LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "qwen3.5:9b-mlx" {
		t.Errorf("Name = %q", m.Name)
	}
	if m.BaseURL != "" {
		t.Errorf("BaseURL = %q, want nothing filled in", m.BaseURL)
	}
	if err := m.Validate(); !errors.Is(err, ErrUnset) {
		t.Errorf("Validate = %v, want ErrUnset for the missing server", err)
	}
	if !strings.HasSuffix(source, ModelFileName) {
		t.Errorf("source = %q", source)
	}
}

func TestPickModelPrefersTheFamily(t *testing.T) {
	ollama := []string{"gemma4:12b-mlx", "gpt-oss:20b", "qwen3.5:9b-mlx"}
	llamacpp := []string{"ggml-org/gpt-oss-20b-GGUF:MXFP4", "unsloth/Qwen3-8B-GGUF"}

	for _, tc := range []struct {
		what    string
		names   []string
		current string
		want    string
	}{
		{"the name the server uses", ollama, "gpt-oss:20b", "gpt-oss:20b"},
		{"another spelling of the family", llamacpp, "gpt-oss:20b", "ggml-org/gpt-oss-20b-GGUF:MXFP4"},
		{"a model already chosen", ollama, "qwen3.5:9b-mlx", "qwen3.5:9b-mlx"},
		{"nothing chosen yet", ollama, "", "gpt-oss:20b"},
		{"nothing of the family", []string{"llama3:8b"}, "", ""},
		{"no list at all", nil, "whatever", "whatever"},
		{"no list and nothing chosen", nil, "", ""},
	} {
		if got := PickModel(tc.names, tc.current); got != tc.want {
			t.Errorf("%s: PickModel(%v, %q) = %q, want %q", tc.what, tc.names, tc.current, got, tc.want)
		}
	}
}

func TestNormalizeURLTrimsWhatVomitAddsBack(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"localhost:9931", "http://localhost:9931"},
		{"http://localhost:9931/v1", "http://localhost:9931"},
		{"http://localhost:9931/v1/", "http://localhost:9931"},
		{" https://api.example.com/openai/v1 ", "https://api.example.com/openai"},
		{"http://localhost:9931", "http://localhost:9931"},
	} {
		if got := NormalizeURL(tc.in); got != tc.want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAuthTokenComesFromTheEnvironment(t *testing.T) {
	xdg(t)
	t.Setenv("VOMIT_TEST_KEY", "sk-secret")

	m := Apply(testModel(), Model{AuthToken: "${VOMIT_TEST_KEY}"})
	if c := m.Client(); c.Token != "sk-secret" {
		t.Errorf("Token = %q, want the value read from the environment", c.Token)
	}
}

func TestApplyKeepsBaseWhereOverrideIsEmpty(t *testing.T) {
	base := Model{BaseURL: "http://a", Name: "m1", AuthHeader: "X-Key"}
	got := Apply(base, Model{Name: "m2"})
	if got.Name != "m2" {
		t.Errorf("Name = %q, want the override", got.Name)
	}
	if got.BaseURL != "http://a" || got.AuthHeader != "X-Key" {
		t.Errorf("got %+v, want the rest of the base kept", got)
	}
}

func TestWriteModelWritesReadableJSON(t *testing.T) {
	dir := xdg(t)

	if _, err := WriteModel(testModel(), false); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, ModelFileName))
	if err != nil {
		t.Fatal(err)
	}
	var m Model
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("the file it wrote does not parse: %v", err)
	}
	if m.Name != testModel().Name {
		t.Errorf("model = %q", m.Name)
	}
}

func TestPromptPrefersConfigFile(t *testing.T) {
	dir := xdg(t)

	body, source := Prompt()
	if body != EmbeddedPrompt() || source != "embedded" {
		t.Errorf("with no file: source = %q", source)
	}

	if _, err := WritePrompt(false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, PromptFileName)
	if err := os.WriteFile(path, []byte("custom directive"), 0o644); err != nil {
		t.Fatal(err)
	}

	body, source = Prompt()
	if body != "custom directive" {
		t.Errorf("body = %q", body)
	}
	if source != path {
		t.Errorf("source = %q, want %q", source, path)
	}
}

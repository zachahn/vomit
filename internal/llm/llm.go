package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/zachahn/vomit/internal/cut"
)

const (
	chatPath   = "/v1/chat/completions"
	modelsPath = "/v1/models"
)

type Client struct {
	BaseURL string
	Model   string
	Header  string
	Token   string
	HTTP    *http.Client
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (c *Client) Chat(ctx context.Context, system, user string, onToken func(string)) error {
	body, err := json.Marshal(request{
		Model: c.Model,
		Messages: []message{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream:      true,
		Temperature: 0.2,
	})
	if err != nil {
		return err
	}

	resp, err := c.send(ctx, http.MethodPost, chatPath, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return c.statusError(resp, chatPath)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		done, err := c.consume(line, onToken)
		if err != nil {
			return err
		}
		if done {
			break
		}
	}
	return sc.Err()
}

func (c *Client) consume(line []byte, onToken func(string)) (bool, error) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return false, nil
	}
	payload := bytes.TrimSpace(line[len("data:"):])
	if string(payload) == "[DONE]" {
		return true, nil
	}
	var chunk streamChunk
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return false, nil
	}
	if chunk.Error.Message != "" {
		return true, fmt.Errorf("%s: %s", c.Model, chunk.Error.Message)
	}
	for _, ch := range chunk.Choices {
		if ch.Delta.Content != "" && onToken != nil {
			onToken(ch.Delta.Content)
		}
	}
	return false, nil
}

func (c *Client) Models(ctx context.Context) ([]string, error) {
	resp, err := c.send(ctx, http.MethodGet, modelsPath, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, c.statusError(resp, modelsPath)
	}

	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("%s%s: %w", c.BaseURL, modelsPath, err)
	}

	names := make([]string, 0, len(list.Data))
	for _, m := range list.Data {
		if m.ID != "" {
			names = append(names, m.ID)
		}
	}
	sort.Strings(names)
	return names, nil
}

func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		payload = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, payload)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authorize(req)

	resp, err := c.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.BaseURL, err)
	}
	return resp, nil
}

func (c *Client) authorize(req *http.Request) {
	if c.Token == "" {
		return
	}
	name := c.Header
	if name == "" {
		name = "Authorization"
	}
	value := c.Token
	if strings.EqualFold(name, "Authorization") && !strings.Contains(value, " ") {
		value = "Bearer " + value
	}
	req.Header.Set(name, value)
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) statusError(resp *http.Response, path string) error {
	var buf bytes.Buffer
	buf.ReadFrom(io.LimitReader(resp.Body, 4<<10))
	msg := strings.TrimSpace(buf.String())
	if short := cut.Bytes(msg, 300); short != msg {
		msg = short + "…"
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%s rejected the credentials (%s): %s", c.BaseURL, resp.Status, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%s has no %s (%s): %s", c.BaseURL, path, resp.Status, msg)
	}
	return fmt.Errorf("%s returned %s: %s", c.BaseURL, resp.Status, msg)
}

type request struct {
	Model       string    `json:"model"`
	Messages    []message `json:"messages"`
	Stream      bool      `json:"stream"`
	Temperature float64   `json:"temperature"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

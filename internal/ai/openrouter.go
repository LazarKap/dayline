// Package ai applies a correction with a model on OpenRouter.
package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/LazarKap/dayline/internal/config"
	"github.com/LazarKap/dayline/internal/store"
)

const prompt = `You keep one person's daily work list accurate. They corrected one item in their own words.
Reply with JSON only: {"reply": str, "actions": [..], "facts": [str]}.
- reply: one or two short sentences to the person. Say what you understood, then what you changed.
- actions: changes to the list. Each is {"op": "done"|"drop"|"reopen"|"focus"|"unfocus", "id": int},
  {"op": "update", "id": int, "fields": {"title"|"body"|"goal"|"who"|"kind"|"due"|"promised": ..}} or
  {"op": "create", "fields": {"kind": "ask"|"moved"|"fyi", "title": str, "goal"?: str, "body"?: str}}.
  "due" is a YYYY-MM-DD date ("" clears it): the item moves into the day's focus by itself from that day.
  "promised": true marks something the person owes to someone. Never invent a due date.
  Use only ids from open_items. Also fix other open items that the correction makes wrong.
  When an occasion has passed but the work may still be owed, reword the item instead of closing it.
- facts: lasting facts worth keeping in their notes, each a full sentence that stands alone; [] if none.
If the correction is unclear, change nothing and ask one question in reply.`

// OpenRouter returns nil without a key: corrections then wait for an agent.
func OpenRouter(cfg config.Config) store.AIFunc {
	chat := Chat(cfg)
	if chat == nil {
		return nil
	}
	return func(payload any) (r store.Reply, err error) {
		user, _ := json.Marshal(payload)
		text, err := chat(prompt, string(user))
		if err != nil {
			return r, err
		}
		return r, json.Unmarshal([]byte(text), &r)
	}
}

// Model answers one system and user message with the JSON object in its reply.
type Model func(system, user string) (string, error)

// Chat is the model on OpenRouter, or on any endpoint that speaks the same protocol (DAYLINE_AI_URL). Nil without a key.
func Chat(cfg config.Config) Model {
	if cfg.APIKey == "" {
		return nil
	}
	endpoint := "https://openrouter.ai/api/v1/chat/completions"
	if u := os.Getenv("DAYLINE_AI_URL"); u != "" {
		endpoint = u
	}
	return func(system, user string) (string, error) {
		body, _ := json.Marshal(map[string]any{"model": cfg.Model, "temperature": 0, "messages": []map[string]string{
			{"role": "system", "content": system}, {"role": "user", "content": user}}})
		req, _ := http.NewRequest("POST", endpoint, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			return "", fmt.Errorf("openrouter %d: %.200s", res.StatusCode, raw)
		}
		var out struct {
			Choices []struct {
				Message struct{ Content string } `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
			return "", fmt.Errorf("openrouter: no answer in %.200s", raw)
		}
		text := out.Choices[0].Message.Content // models wrap JSON in prose or fences: take the outer braces
		i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
		if i < 0 || j < i {
			return "", fmt.Errorf("the model did not answer with JSON: %.200s", text)
		}
		return text[i : j+1], nil
	}
}

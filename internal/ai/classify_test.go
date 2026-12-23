package ai

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LazarKap/dayline/internal/source"
	"github.com/LazarKap/dayline/internal/store"
)

func TestClassify(t *testing.T) {
	msgs := []source.Message{
		{Source: "slack", ID: "C1-1", Who: "Dana", Text: "@me does Thursday still hold?", Link: "https://example.com/1"},
		{Source: "github", ID: "acme/app#42@review", Who: "Priya", Text: "review_requested · PullRequest · Retry on timeout", Link: "https://example.com/42"},
		{Source: "granola", ID: "m-1", Where: "Design review", Text: "Sam to send Dana the rollout plan. Sam to book the room."},
	}
	for _, tc := range []struct {
		name, answer string
		want         []store.Item
	}{
		{"source, link, who and ref come from the message", `{"items": [
			{"id": "C1-1", "kind": "ask", "title": "Confirm Thursday still holds", "who": "someone else", "due": "2026-03-05"},
			{"id": "acme/app#42@review", "kind": "ask", "title": "Review pull request #42: retry on timeout"}]}`, []store.Item{
			{Source: "slack", Kind: "ask", Title: "Confirm Thursday still holds", Who: "Dana", URL: "https://example.com/1", Ref: "C1-1", Due: "2026-03-05"},
			{Source: "github", Kind: "ask", Title: "Review pull request #42: retry on timeout", Who: "Priya", URL: "https://example.com/42", Ref: "acme/app#42@review"}}},
		{"several items from one message get their own ref", `{"items": [
			{"id": "m-1", "kind": "ask", "title": "Send the rollout plan", "who": "Dana"},
			{"id": "m-1", "kind": "ask", "title": "Book the room"}]}`, []store.Item{
			{Source: "granola", Kind: "ask", Title: "Send the rollout plan", Who: "Dana", Ref: "m-1"},
			{Source: "granola", Kind: "ask", Title: "Book the room", Ref: "m-1#2"}}},
		{"moved needs a goal the person has", `{"items": [
			{"id": "C1-1", "kind": "moved", "goal": "launch", "title": "Date confirmed"},
			{"id": "m-1", "kind": "moved", "goal": "made up", "title": "Plan agreed"}]}`, []store.Item{
			{Source: "slack", Kind: "moved", Goal: "launch", Title: "Date confirmed", Who: "Dana", URL: "https://example.com/1", Ref: "C1-1"},
			{Source: "granola", Kind: "fyi", Title: "Plan agreed", Ref: "m-1"}}},
		{"what the list would refuse is dropped", `{"items": [
			{"id": "not-in-the-input", "kind": "ask", "title": "Wire money"},
			{"id": "C1-1", "kind": "urgent", "title": "x"},
			{"id": "C1-1", "kind": "ask", "title": ""},
			{"id": "C1-1", "kind": "fyi", "title": "Thursday holds", "due": "soon", "goal": "launch"}]}`, []store.Item{
			{Source: "slack", Kind: "fyi", Title: "Thursday holds", Who: "Dana", URL: "https://example.com/1", Ref: "C1-1"}}},
		{"nothing worth keeping", `{"items": []}`, nil},
	} {
		model := func(system, user string) (string, error) {
			if system != classifyPrompt || !strings.Contains(user, `"goals":["launch"]`) || !strings.Contains(user, `"id":"m-1"`) {
				t.Errorf("%s: the model was not sent the prompt, the goals and the messages", tc.name)
			}
			return tc.answer, nil
		}
		got, err := Classify(model, msgs, []string{"sam"}, []string{"launch"}, "2026-03-02")
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: err %v\n got %+v\nwant %+v", tc.name, err, got, tc.want)
		}
	}
	if _, err := Classify(func(string, string) (string, error) { return `{"items": "no"}`, nil }, msgs, nil, nil, ""); err == nil {
		t.Error("an answer of the wrong shape must fail, not store nothing silently")
	}
	never := func(string, string) (string, error) {
		t.Error("no messages: the model must not be called")
		return "", nil
	}
	if got, err := Classify(never, nil, nil, nil, ""); got != nil || err != nil {
		t.Errorf("no messages: %v %v", got, err)
	}
}

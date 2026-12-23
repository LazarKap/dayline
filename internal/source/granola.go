package source

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Granola has no API key for everyone, but its MCP server lets any client register itself and sign the person in
// (OAuth dynamic client registration, PKCE). This is a minimal MCP client: two fixed read tools, nothing else.

var granolaMCP = "https://mcp.granola.ai/mcp"

func connectGranola(ctx context.Context, _ Ask, out io.Writer) error {
	// discovery: the MCP server names its authorization server, which names its endpoints
	u, _ := url.Parse(granolaMCP)
	var res struct {
		Servers []string `json:"authorization_servers"`
		Scopes  []string `json:"scopes_supported"`
	}
	if err := call(ctx, "GET", u.Scheme+"://"+u.Host+"/.well-known/oauth-protected-resource", nil, nil, &res); err != nil {
		return err
	}
	if len(res.Servers) == 0 {
		return errors.New("granola names no authorization server")
	}
	var as struct {
		Authorize string   `json:"authorization_endpoint"`
		Token     string   `json:"token_endpoint"`
		Register  string   `json:"registration_endpoint"`
		Scopes    []string `json:"scopes_supported"`
	}
	if err := call(ctx, "GET", strings.TrimSuffix(res.Servers[0], "/")+"/.well-known/oauth-authorization-server", nil, nil, &as); err != nil {
		return err
	}
	if as.Register == "" {
		return errors.New("granola does not accept unknown clients (no registration endpoint)")
	}
	reg, _ := json.Marshal(map[string]any{"client_name": "dayline", "redirect_uris": []string{redirectURI()},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none"})
	var cl struct {
		ID string `json:"client_id"`
	}
	if err := post(ctx, as.Register, nil, reg, &cl); err != nil {
		return err
	}
	scopes := res.Scopes
	for _, s := range as.Scopes {
		if s == "offline_access" { // without it there is no refresh token and the sign-in lasts an hour
			scopes = append(scopes, s)
		}
	}
	creds := map[string]string{"client_id": cl.ID}
	code, verifier, err := signIn(ctx, as.Authorize, url.Values{"client_id": {cl.ID}, "scope": {strings.Join(scopes, " ")},
		"resource": {granolaMCP}}, out)
	if err != nil {
		return err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {cl.ID}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirectURI()}, "resource": {granolaMCP}}
	if err := token(ctx, as.Token, form, creds); err != nil {
		return err
	}
	fmt.Fprintln(out, "granola: connected")
	return save("granola", creds)
}

// post sends JSON and reads the answer, which an MCP server may send as JSON or as one server-sent event.
func post(ctx context.Context, u string, hdr map[string]string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s%s: %s", req.URL.Host, req.URL.Path, res.Status)
	}
	if id := res.Header.Get("Mcp-Session-Id"); id != "" && hdr != nil {
		hdr["Mcp-Session-Id"] = id
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(nil, 16<<20)
		for sc.Scan() { // the last data line is the response; earlier ones are progress notices
			if d, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
				raw = []byte(d)
			}
		}
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// tool calls one MCP tool and returns its text.
func tool(ctx context.Context, hdr map[string]string, name string, args map[string]any) (string, error) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args}})
	var res struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
		Error *struct{ Message string }
	}
	if err := post(ctx, granolaMCP, hdr, body, &res); err != nil {
		return "", err
	}
	var text []string
	for _, c := range res.Result.Content {
		text = append(text, c.Text)
	}
	if res.Error != nil || res.Result.IsError {
		if res.Error != nil {
			text = []string{res.Error.Message}
		}
		return "", fmt.Errorf("granola %s: %s", name, clip(strings.Join(text, " "), 200))
	}
	return strings.Join(text, "\n"), nil
}

var (
	uuid    = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	meeting = regexp.MustCompile(`(?s)<meeting\b.*?</meeting>`)
	title   = regexp.MustCompile(`title="([^"]*)"`)
)

func fetchGranola(ctx context.Context, since time.Time, step func(string, string)) ([]Message, error) {
	tok, _, err := access(ctx, "granola")
	if err != nil {
		return nil, err
	}
	hdr := map[string]string{"Authorization": "Bearer " + tok}
	hello, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "dayline", "version": "1"}}})
	if err := post(ctx, granolaMCP, hdr, hello, nil); err != nil {
		return nil, err
	}
	hdr["MCP-Protocol-Version"] = "2025-06-18"
	if err := post(ctx, granolaMCP, hdr, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`), nil); err != nil {
		return nil, err
	}
	found, err := tool(ctx, hdr, "search_meetings", map[string]any{"from_date": since.Format("2006-01-02"),
		"to_date": time.Now().Format("2006-01-02"), "limit": 10})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, id := range uuid.FindAllString(found, -1) {
		if len(ids) < 10 && !strings.Contains(strings.Join(ids, " "), id) { // get_meetings takes ten
			ids = append(ids, id)
		}
	}
	step("Granola", fmt.Sprintf("%d meeting(s)", len(ids)))
	if len(ids) == 0 {
		return nil, nil
	}
	notes, err := tool(ctx, hdr, "get_meetings", map[string]any{"meeting_ids": ids, "attachments": "none"})
	if err != nil {
		return nil, err
	}
	// ponytail: the notes come as <meeting> blocks of text; they are passed on whole, cut to size, not parsed
	// field by field. If the shape differs, the whole answer goes on as one message.
	blocks := meeting.FindAllString(notes, -1)
	if len(blocks) == 0 {
		blocks = []string{notes}
	}
	var out []Message
	for i, b := range blocks {
		m := Message{Source: "granola", ID: uuid.FindString(b), Text: clip(b, 6000)}
		if m.ID == "" {
			m.ID = fmt.Sprintf("notes-%s-%d", since.Format("2006-01-02"), i)
		}
		if t := title.FindStringSubmatch(b); t != nil {
			m.Where = t[1]
		}
		out = append(out, m)
	}
	step("Granola", fmt.Sprintf("notes of %d meeting(s)", len(out)))
	return out, nil
}

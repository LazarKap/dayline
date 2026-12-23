package source

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// Browser sign-in for a public client: authorization code with PKCE, the code coming back to a local port.
// No client secret exists anywhere; the proof is the verifier this process made up.

// redirectAddr is fixed because an OAuth app has to register its redirect URL in advance.
var redirectAddr = "localhost:38917"

func redirectURI() string { return "http://" + redirectAddr + "/callback" }

var openBrowser = func(u string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	exec.Command(name, u).Start()
}

func randomString() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// signIn sends the person to authURL and waits for the code. params carries client_id, scopes and anything else
// the provider wants; the PKCE challenge, state and redirect are added here.
func signIn(ctx context.Context, authURL string, params url.Values, out io.Writer) (code, verifier string, err error) {
	verifier, state := randomString(), randomString()
	sum := sha256.Sum256([]byte(verifier))
	params.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	params.Set("code_challenge_method", "S256")
	params.Set("state", state)
	params.Set("redirect_uri", redirectURI())
	params.Set("response_type", "code")

	_, port, _ := net.SplitHostPort(redirectAddr)
	type result struct{ code, err string }
	got := make(chan result, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/callback" || q.Get("state") != state {
			http.Error(w, "not the sign-in dayline started", http.StatusBadRequest)
			return
		}
		fmt.Fprintln(w, "dayline: signed in. You can close this tab.")
		select {
		case got <- result{q.Get("code"), q.Get("error")}:
		default:
		}
	})}
	// a browser may resolve localhost to either loopback address
	listening := false
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		if l, err := net.Listen("tcp", host+":"+port); err == nil {
			listening = true
			go srv.Serve(l)
		}
	}
	if !listening {
		return "", "", fmt.Errorf("port %s is in use: close what holds it and try again", port)
	}
	defer srv.Close()

	u := authURL + "?" + params.Encode()
	fmt.Fprintf(out, "Opening the browser to sign in. If it does not open, go to:\n%s\n", u)
	openBrowser(u)
	select {
	case r := <-got:
		if r.code == "" {
			return "", "", fmt.Errorf("sign-in was not approved: %s", r.err)
		}
		return r.code, verifier, nil
	case <-time.After(5 * time.Minute):
		return "", "", errors.New("no sign-in within five minutes")
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
}

// token asks a token endpoint for tokens and puts them in creds. Slack nests a user token under authed_user.
func token(ctx context.Context, tokenURL string, form url.Values, creds map[string]string) error {
	type tok struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int64  `json:"expires_in"`
	}
	var res struct {
		tok
		User  tok    `json:"authed_user"`
		Error string `json:"error"`
	}
	if err := call(ctx, "POST", tokenURL, nil, form, &res); err != nil {
		return err
	}
	t := res.tok
	if res.User.Access != "" {
		t = res.User
	}
	if t.Access == "" {
		return fmt.Errorf("no token: %s", res.Error)
	}
	creds["token"], creds["token_url"] = t.Access, tokenURL
	delete(creds, "expires")
	if t.Refresh != "" { // rotating: the old refresh token is dead from now on
		creds["refresh"] = t.Refresh
	}
	if t.Expires > 0 {
		creds["expires"] = strconv.FormatInt(time.Now().Unix()+t.Expires, 10)
	}
	return nil
}

// access returns a token that works now, refreshing and storing an expiring one first.
func access(ctx context.Context, name string) (string, map[string]string, error) {
	creds, ok := Load(name)
	if !ok {
		return "", nil, fmt.Errorf("%s is not connected: dayline connect %s", name, name)
	}
	exp, _ := strconv.ParseInt(creds["expires"], 10, 64)
	if exp == 0 || time.Now().Unix() < exp-60 {
		return creds["token"], creds, nil
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {creds["refresh"]}, "client_id": {creds["client_id"]}}
	if err := token(ctx, creds["token_url"], form, creds); err != nil {
		return "", nil, fmt.Errorf("%s sign-in expired (%v): dayline connect %s", name, err, name)
	}
	return creds["token"], creds, save(name, creds)
}

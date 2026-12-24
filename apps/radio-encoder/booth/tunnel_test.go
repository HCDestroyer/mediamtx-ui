package booth

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"nodo/radioenc/wg"
)

// A code as a Nodo server makes it (the keys are only well formed: nothing answers at tv.example).
const testCode = `{"e":"tv.example:51820","s":"HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw=","k":"YAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=","a":"10.255.0.2/24","n":["10.255.0.0/24"],"r":"http://10.255.0.1:51820/nodo-wg/register","t":"secreto"}`

func encodedTestCode(t *testing.T) string {
	var c wg.JoinCode
	if err := json.Unmarshal([]byte(testCode), &c); err != nil {
		t.Fatal(err)
	}
	return c.Encode()
}

func TestTunnelAPI(t *testing.T) {
	b, path := newBooth(t)
	s := NewWindowServer(b, ui)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client()
	do(t, c, "GET", s.Enter(strings.TrimPrefix(srv.URL, "http://")), "")
	if code, body := do(t, c, "GET", srv.URL+"/api/tunnel", ""); code != 200 || !strings.Contains(body, `"joined":false`) {
		t.Fatalf("no tunnel: %d %s", code, body)
	}
	if code, body := do(t, c, "POST", srv.URL+"/api/tunnel", `{"code":"hola"}`); code != 400 || !strings.Contains(body, "join code") {
		t.Fatalf("a wrong code: %d %s", code, body)
	}
	code, body := do(t, c, "POST", srv.URL+"/api/tunnel", `{"code":"`+encodedTestCode(t)+`"}`)
	if code != 200 || !strings.Contains(body, `"joined":true`) || !strings.Contains(body, `"server":"10.255.0.1"`) || !strings.Contains(body, `"address":"10.255.0.2"`) {
		t.Fatalf("join: %d %s", code, body)
	}
	if strings.Contains(body, "secreto") || strings.Contains(body, "YAnz5") {
		t.Fatalf("the answer shows the secret or the key: %s", body)
	}
	// The settings never show the tunnel's key, and saving them keeps the tunnel.
	_, set := do(t, c, "GET", srv.URL+"/api/settings", "")
	if strings.Contains(set, "tunnel") || strings.Contains(set, "secreto") {
		t.Fatalf("settings show the tunnel: %s", set)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/settings", set); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"registerURL": "http://10.255.0.1:51820/nodo-wg/register"`) {
		t.Fatalf("the file lost the tunnel: %s", raw)
	}
	if code, _ := do(t, c, "DELETE", srv.URL+"/api/tunnel", "{}"); code != 200 {
		t.Fatalf("leave: %d", code)
	}
	if _, body := do(t, c, "GET", srv.URL+"/api/tunnel", ""); !strings.Contains(body, `"joined":false`) {
		t.Fatalf("after leaving: %s", body)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "tunnel") {
		t.Fatalf("the file keeps the tunnel: %s", raw)
	}
}

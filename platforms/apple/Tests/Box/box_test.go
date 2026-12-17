package tunnel

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestEmbeddedMeasurementBox(t *testing.T) {
	l, err := localListener(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f := newMeasureFixture(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.serveFixture(c)
		}
	}()
	checkMeasurements(t, f, l.Addr().(*net.TCPAddr).Port, openMeasurementBox)
}

func TestEmbeddedSSHEncryptedKey(t *testing.T) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	passphrase := randomToken()
	block, err := ssh.MarshalPrivateKeyWithPassphrase(key, "fixture", []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	node := map[string]any{
		"tag": "fixture", "type": "ssh", "server": "127.0.0.1", "server_port": 22, "user": "fixture",
		"private_key": strings.Split(strings.TrimSpace(string(pem.EncodeToMemory(block))), "\n"),
		"private_key_passphrase": passphrase, "host_key": []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host)))},
	}
	r, ok := parseMeasure(jsonText(measureRequest{Action: "delay", Node: node}))
	if !ok {
		t.Fatal("valid encrypted inline SSH identity rejected by tester")
	}
	_, stop, err := openMeasurementBox(t.Context(), r.Node)
	if err != nil {
		t.Fatal("core did not accept encrypted inline SSH identity")
	}
	stop()
	r.Node["private_key_passphrase"] = "wrong"
	if _, stop, err = openMeasurementBox(t.Context(), r.Node); err == nil {
		stop()
		t.Fatal("incorrect key passphrase accepted")
	}
}

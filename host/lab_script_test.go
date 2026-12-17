//go:build !infin_router

package main

import (
	"strings"
	"testing"
	"time"
)

func TestLocalLabJS(t *testing.T) {
	payload := scriptInput{Code: `const value=JSON.parse($response.body); value.number+=2; $persistentStore.write(value.number,"count"); $notification.post("done"); $done({body:JSON.stringify(value),env:[typeof require,typeof fetch,typeof process,typeof $httpClient]})`, Values: map[string]any{"response": result{"body": `{"number":3}`}}}
	data, err := runLabScript(t.Context(), payload)
	if err != nil || data.Store["count"] != "5" || len(data.Notices) != 1 || strings.Count(string(data.Done), "undefined") != 4 {
		t.Fatalf("script did not complete: %v", err)
	}
	for _, code := range []string{"not js () !!", "$done({});$done({})", "fetch('https://example.invalid')", "while(true){}", "$done({data:'a'.repeat(5e6)})"} {
		start := time.Now()
		if _, err = runLabScript(t.Context(), scriptInput{Code: code}); err == nil || time.Since(start) > 4*time.Second {
			t.Fatal("expected bounded error")
		}
	}
}

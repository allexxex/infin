package main

import (
	"context"
	"encoding/json"
	"net/http"
)

// The endpoint is available on the authenticated loopback controller of
// the bundled build. Never ask a public resolver/service for telemetry.
func (t *target) readQUIC(ctx context.Context) ([]quicCounters, error) {
	data, err := t.call(ctx, http.MethodGet, "/infin/quic", nil)
	if err != nil {
		return nil, err
	}
	var out []quicCounters
	if err = json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

//go:build !infin_router

package main

import (
	"net/http"
	"os/exec"
)

func setupGatewayChild(cmd *exec.Cmd) { setupChild(cmd) }

func (s *server) serveGateway(w http.ResponseWriter, r *http.Request) {
	req := gatewayRequest{Action: "status"}
	if r.Method == http.MethodPost && !decode(w, r, &req) {
		return
	}
	data, e := s.gateway.handle(req, s.core)
	if e != nil {
		fail(w, 422, e.Error())
		return
	}
	reply(w, 200, data)
}

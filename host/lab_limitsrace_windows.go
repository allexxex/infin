//go:build race && !infin_router && windows

package main

// The Windows race detector reserves shadow memory before main. Production
// workers keep their regular 128 MiB hard cap even on this same machine.
const scriptShadowBytes = 768 << 20

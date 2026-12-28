//go:build !js || !wasm

// Package main is the browser conversion entry point; main.go builds only for
// js/wasm. This placeholder keeps native `go build ./...` and `go vet ./...`
// from rejecting the directory as having no buildable Go files.
package main

func main() {}

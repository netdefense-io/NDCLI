package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Any argument used to start the server on the default config, whose server
// is production: --help waited on stdin as an MCP server. Help and the version
// answer and exit, --conf picks the config, and anything else is refused, all
// before a config is loaded.
func TestParseArgs(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "dev.yaml")
	if err := os.WriteFile(conf, []byte("controlplane:\n  host: https://dev.example.test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "typo.yaml")
	for _, tc := range []struct {
		name     string
		args     []string
		wantExit bool
		wantErr  string
		wantOut  string
		wantConf string
	}{
		{name: "no arguments", args: nil},
		{name: "--help", args: []string{"--help"}, wantExit: true, wantOut: "--conf <file>"},
		{name: "-h", args: []string{"-h"}, wantExit: true, wantOut: "Usage:"},
		{name: "--version", args: []string{"--version"}, wantExit: true, wantOut: "netdefense-mcp version "},
		{name: "--conf", args: []string{"--conf", conf}, wantConf: conf},
		{name: "--conf=", args: []string{"--conf=" + conf}, wantConf: conf},
		{name: "--conf of a file that is not there", args: []string{"--conf", missing}, wantErr: "typo.yaml"},
		{name: "an empty --conf=", args: []string{"--conf="}, wantErr: "--conf needs a file"},
		{name: "an empty --conf", args: []string{"--conf", ""}, wantErr: "--conf needs a file"},
		{name: "--conf of a directory", args: []string{"--conf", filepath.Dir(conf)}, wantErr: "not a regular file"},
		{name: "a bare --", args: []string{"--"}},
		{name: "a word after --", args: []string{"--", "help"}, wantErr: `unexpected argument "help"`},
		{name: "an unknown flag", args: []string{"--verbose"}, wantErr: "-verbose"},
		{name: "a word", args: []string{"help"}, wantErr: `unexpected argument "help"`},
		{name: "--conf without a file", args: []string{"--conf"}, wantErr: "conf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			opts, err := parseArgs(tc.args, &out)
			switch {
			case tc.wantExit:
				if !errors.Is(err, errExit) {
					t.Fatalf("err = %v, want the server not to start", err)
				}
			case tc.wantErr != "":
				if err == nil || errors.Is(err, errExit) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, tc.wantErr)
				}
			default:
				if err != nil {
					t.Fatalf("err = %v, want the server to start", err)
				}
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want %q", out.String(), tc.wantOut)
			}
			if !tc.wantExit && out.Len() > 0 {
				t.Errorf("output = %q: stdout is the MCP channel, nothing may be printed before the server", out.String())
			}
			if tc.wantErr == "" && opts.configPath != tc.wantConf {
				t.Errorf("config path = %q, want %q", opts.configPath, tc.wantConf)
			}
		})
	}
}

func TestParseArgsReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		env     string
		want    bool
		wantErr string
	}{
		{name: "default", want: false},
		{name: "--read-only", args: []string{"--read-only"}, want: true},
		{name: "NDCLI_MCP_READ_ONLY=true", env: "true", want: true},
		{name: "NDCLI_MCP_READ_ONLY=1", env: "1", want: true},
		{name: "NDCLI_MCP_READ_ONLY=false", env: "false", want: false},
		{name: "the flag wins over a false variable", args: []string{"--read-only"}, env: "false", want: true},
		{name: "a value that is not a boolean", env: "yes please", wantErr: "NDCLI_MCP_READ_ONLY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NDCLI_MCP_READ_ONLY", tc.env)
			opts, err := parseArgs(tc.args, io.Discard)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if opts.server.ReadOnly != tc.want {
				t.Errorf("readOnly = %v, want %v", opts.server.ReadOnly, tc.want)
			}
		})
	}
}

func TestParseArgsApproval(t *testing.T) {
	for _, tc := range []struct {
		env     string
		want    bool
		wantErr bool
	}{
		{env: "", want: false},
		{env: "on", want: false},
		{env: "off", want: true},
		{env: "false", wantErr: true},
		{env: "OFF", wantErr: true},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv("NDCLI_MCP_APPROVAL", tc.env)
			opts, err := parseArgs(nil, io.Discard)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "NDCLI_MCP_APPROVAL") {
					t.Fatalf("err = %v, want one naming NDCLI_MCP_APPROVAL", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if opts.server.NoApproval != tc.want {
				t.Errorf("NoApproval = %v, want %v", opts.server.NoApproval, tc.want)
			}
		})
	}
}

package main

import "testing"

func TestComposeOrigin(t *testing.T) {
	off := false
	p := Project{ID: "demo", Name: "demo", MachineID: "remote"}
	p.SubdomainLabel = allocateProjectLabel(p, []Project{{ID: "demo"}})
	if p.SubdomainLabel == "demo" || !setComposeOrigin(&p, "example.org", false) || p.EnvVars["APP_ORIGIN"] != "https://"+p.SubdomainLabel+".example.org" {
		t.Fatal("expected final allocated host")
	}
	p.AutoSubdomain = &off
	p.Host = "custom.example.org"
	p.EnvVars["APP_ORIGIN"] = ""
	if !setComposeOrigin(&p, "example.org", false) || p.EnvVars["APP_ORIGIN"] != "https://custom.example.org" {
		t.Fatal("expected custom origin")
	}
	p.Host = ""
	if !setComposeOrigin(&p, "", false) || p.EnvVars["APP_ORIGIN"] != "https://custom.example.org" {
		t.Fatal("manual value overwritten")
	}
	p.EnvVars = nil
	if setComposeOrigin(&p, "example.org", true) {
		t.Fatal("unexpected domain with automatic assignment disabled")
	}
}

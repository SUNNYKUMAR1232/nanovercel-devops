package main

import "testing"

func TestDeriveInternalConnectionURL(t *testing.T) {
	got, ok := DeriveInternalConnectionURL(ComposeService{Name: "db", Type: "postgresql"}, "stagepass", "p@ss", "stagepass")
	if !ok || got != "postgresql://stagepass:p%40ss@db:5432/stagepass" {
		t.Fatalf("got %q", got)
	}
	if name := connectionEnvName(ComposeService{Name: "db"}); name != "DB_URL" {
		t.Fatal(name)
	}
}

package main

import "testing"

func TestAnalyzeCompose(t *testing.T) {
	p := AnalyzeCompose([]byte(`services:
  db:
    image: postgres:16
    environment:
      POSTGRES_PASSWORD: ${DB_PASSWORD:?required}
  web:
    image: ghcr.io/acme/web
    depends_on:
      - db
    ports:
      - "8080:8080"
    privileged: true`))
	if len(p.Services) != 2 || p.Services[0].Name != "db" {
		t.Fatalf("services=%+v", p.Services)
	}
	if len(p.Services[1].DependsOn) != 1 || p.Services[1].DependsOn[0] != "db" {
		t.Fatalf("dependencies=%+v", p.Services[1].DependsOn)
	}
	if len(p.Variables) != 1 || p.Variables[0].Name != "DB_PASSWORD" {
		t.Fatalf("variables=%+v", p.Variables)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("warnings=%v", p.Warnings)
	}
}

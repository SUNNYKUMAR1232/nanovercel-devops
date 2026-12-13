package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnalyzeCompose(t *testing.T) {
	p := AnalyzeCompose([]byte(`services:
  db:
    image: postgres:16
    volumes:
      - db-data:/var/lib/postgresql/data
    environment:
      POSTGRES_PASSWORD: ${DB_PASSWORD:?required}
  web:
    image: ghcr.io/acme/web
    depends_on:
      - db
  migrate:
    image: stagepass-api
    command: prisma migrate deploy
    ports:
      - "8080:8080"
    privileged: true`))
	if len(p.Services) != 3 || p.Services[0].Name != "db" {
		t.Fatalf("services=%+v", p.Services)
	}
	if len(p.Services[2].DependsOn) != 1 || p.Services[2].DependsOn[0] != "db" {
		t.Fatalf("dependencies=%+v", p.Services[2].DependsOn)
	}
	if !p.Services[1].Migration {
		t.Fatalf("migration service not detected: %+v", p.Services)
	}
	if len(p.Variables) != 1 || p.Variables[0].Name != "DB_PASSWORD" {
		t.Fatalf("variables=%+v", p.Variables)
	}
	if len(p.Warnings) != 1 {
		t.Fatalf("warnings=%v", p.Warnings)
	}
}

func TestAnalyzeComposeReleaseLayout(t *testing.T) {
	p := AnalyzeCompose([]byte(`services:
  db:
    image: postgres:16-alpine
  api:
    build:
      target: api
  web:
    build:
      target: web
    ports: ["127.0.0.1:8180:8080"]
  migrate:
    build:
      target: migrate
volumes:
  pgdata:`))
	if len(p.Services) != 4 {
		t.Fatal(p.Services)
	}
	encoded, err := json.Marshal(p)
	if err != nil || !strings.Contains(string(encoded), `"name":"web"`) || !strings.Contains(string(encoded), `"public":true`) {
		t.Fatal(string(encoded), err)
	}
	byName := map[string]ComposeService{}
	for _, service := range p.Services {
		byName[service.Name] = service
	}
	if byName["db"].Type != "postgresql" || byName["api"].Type != "backend" || byName["web"].Type != "frontend" {
		t.Fatalf("service types=%+v", byName)
	}
	if !byName["web"].Public || len(byName["web"].Ports) != 1 || byName["web"].Ports[0] != "127.0.0.1:8180:8080" {
		t.Fatalf("public web=%+v", byName["web"])
	}
	if !byName["migrate"].Migration {
		t.Fatalf("migration service=%+v", byName["migrate"])
	}
}

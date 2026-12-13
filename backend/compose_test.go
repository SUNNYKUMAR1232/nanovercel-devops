package main

import "testing"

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

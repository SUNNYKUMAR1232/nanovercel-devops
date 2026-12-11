package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nanovercel-agent/internal/agent"
	"nanovercel-agent/internal/deployment"
	"nanovercel-agent/internal/docker"
	"nanovercel-agent/internal/systemd"
)

func main() {
	controlPlane := flag.String("control-plane", os.Getenv("NANOVERCEL_URL"), "NanoVercel control plane URL")
	machineID := flag.String("machine-id", os.Getenv("NANOVERCEL_MACHINE_ID"), "Registered machine ID")
	secret := flag.String("secret", os.Getenv("NANOVERCEL_AGENT_TOKEN"), "Agent authentication token")
	interval := flag.Duration("interval", 15*time.Second, "Heartbeat and job poll interval")
	flag.Parse()

	if *controlPlane == "" || *machineID == "" {
		log.Fatal("control-plane URL and machine-id are required (via flags or NANOVERCEL_URL / NANOVERCEL_MACHINE_ID)")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	dockerMgr := docker.NewManager()
	systemdMgr := systemd.NewManager()

	hb := agent.NewHeartbeatClient(*controlPlane, *machineID, *secret, *interval)
	jobs := agent.NewJobClient(*controlPlane, *secret, *interval, func(ctx context.Context, job agent.Job) (string, error) {
		switch job.Action {
		case "docker.start":
			return "container started", dockerMgr.StartContainer(ctx, job.Target)
		case "docker.stop":
			return "container stopped", dockerMgr.StopContainer(ctx, job.Target)
		case "docker.restart":
			return "container restarted", dockerMgr.RestartContainer(ctx, job.Target)
		case "docker.logs":
			return dockerMgr.Logs(ctx, job.Target, 100)
		case "systemd.status":
			return systemdMgr.Status(ctx, job.Target)
		case "systemd.restart":
			return "service restarted", systemdMgr.Restart(ctx, job.Target)
		case "systemd.logs":
			return systemdMgr.Logs(ctx, job.Target, 100)
		case "deploy":
			str := func(k string) string {
				if v, ok := job.Payload[k].(string); ok {
					return v
				}
				return ""
			}
			return deployment.Execute(ctx, deployment.DeploySpec{
				ContainerName: job.Target,
				Image:         str("image"),
				PreviousImage: str("previousImage"),
				PortMapping:   str("portMapping"),
				HealthURL:     str("healthUrl"),
			})
		default:
			return "", fmt.Errorf("unsupported action: %s", job.Action)
		}
	})

	log.Printf("nanovercel-agent starting (machine=%s, control-plane=%s)", *machineID, *controlPlane)
	go hb.Run()
	go jobs.Run(ctx)

	<-ctx.Done()
	log.Println("nanovercel-agent shutting down")
}

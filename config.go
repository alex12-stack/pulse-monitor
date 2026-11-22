package main

import (
	"os"
	"strconv"
)

type Config struct {
	Addr             string
	CookieSecure     bool
	SchedulerEnabled bool
	WorkerCount      int
}

func LoadConfig() Config {
	addr := os.Getenv("ADDR")
	if addr == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "8083"
		}
		addr = "localhost:" + port
	}
	workers, err := strconv.Atoi(os.Getenv("WORKER_COUNT"))
	if err != nil || workers < 1 || workers > 32 {
		workers = 3
	}
	return Config{Addr: addr, CookieSecure: os.Getenv("COOKIE_SECURE") != "false", SchedulerEnabled: os.Getenv("SCHEDULER_ENABLED") != "false", WorkerCount: workers}
}

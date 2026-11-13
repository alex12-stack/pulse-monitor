package main

import "os"

type Config struct {
	Addr string
}

func LoadConfig() Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}
	addr := "localhost:" + port
	return Config{Addr: addr}
}

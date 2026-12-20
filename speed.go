package main

import "sync"

type meter struct {
	mu       sync.Mutex
	reset    int64
	used     int64
	requests int
}

func (s *server) known(id string) bool { return id == s.cfg.Name || s.cfg.Agents[id] != "" }

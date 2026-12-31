package main

import (
	"sync"
	"time"
)

type LogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type LogBuffer struct {
	mu      sync.Mutex
	entries []LogEntry
	max     int
}

func NewLogBuffer(max int) *LogBuffer {
	if max <= 0 {
		max = 120
	}
	return &LogBuffer{
		entries: make([]LogEntry, 0, max),
		max:     max,
	}
}

func (lb *LogBuffer) Add(level, msg string) {
	if msg == "" {
		return
	}
	entry := LogEntry{
		Time:    time.Now().Format("15:04:05"),
		Level:   level,
		Message: msg,
	}
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if len(lb.entries) >= lb.max {
		copy(lb.entries, lb.entries[1:])
		lb.entries[len(lb.entries)-1] = entry
		return
	}
	lb.entries = append(lb.entries, entry)
}

func (lb *LogBuffer) List() []LogEntry {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	out := make([]LogEntry, len(lb.entries))
	copy(out, lb.entries)
	return out
}

func (lb *LogBuffer) Clear() {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	lb.entries = lb.entries[:0]
}

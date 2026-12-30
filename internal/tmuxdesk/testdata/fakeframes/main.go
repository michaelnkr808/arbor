package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

func main() {
	log, every, reads := os.Args[1], os.Args[2], os.Args[3] == "reads"
	var frames, keys []string
	for i, arg := range os.Args[4:] {
		if i%2 == 1 {
			keys = append(keys, arg)
			continue
		}
		data, err := os.ReadFile(arg)
		if err != nil {
			panic(err)
		}
		frames = append(frames, strings.ReplaceAll(strings.TrimRight(string(data), "\n"), "\n", "\x1b[K\r\n"))
	}
	tick, err := time.ParseDuration(every)
	if err != nil {
		panic(err)
	}
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	if err := stty.Run(); err != nil {
		panic(err)
	}
	var mu sync.Mutex
	at, ticks := 0, 0
	draw := func() {
		fmt.Printf("\x1b[Htick %d\x1b[K\r\n%s\x1b[K\r\n\x1b[J\x1b[%dC", ticks, frames[at], 1+ticks%2*20)
	}
	fmt.Print("\x1b[2J")
	draw()
	if err := os.WriteFile(log+".pid", []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		panic(err)
	}
	go func() {
		for {
			time.Sleep(tick)
			mu.Lock()
			ticks++
			draw()
			mu.Unlock()
		}
	}()
	if !reads {
		select {}
	}
	out, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	got, key := "", make([]byte, 1)
	for {
		if n, err := os.Stdin.Read(key); err != nil || n == 0 {
			time.Sleep(time.Hour)
			continue
		}
		_, _ = out.Write(key)
		got += string(key)
		mu.Lock()
		if at < len(keys) && strings.HasSuffix(got, keys[at]) {
			at, got = at+1, ""
			draw()
		}
		mu.Unlock()
	}
}

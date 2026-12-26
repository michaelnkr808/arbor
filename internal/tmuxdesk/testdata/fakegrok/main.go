package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	screen, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	log, err := os.OpenFile(os.Args[2], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	every, err := time.ParseDuration(os.Args[3])
	if err != nil {
		panic(err)
	}
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	_ = stty.Run()
	fmt.Print("\x1b[?1049h\x1b[H\x1b[2J" + strings.ReplaceAll(strings.TrimRight(string(screen), "\n"), "\n", "\r\n"))
	go func() {
		for i := 0; ; i++ {
			time.Sleep(every)
			fmt.Printf("\x1b[2;%dH%d", 10+i%2*20, i%10)
		}
	}()
	key := make([]byte, 1)
	for {
		if n, err := os.Stdin.Read(key); err != nil || n == 0 {
			time.Sleep(time.Hour)
			continue
		}
		fmt.Fprintf(log, "%q\n", key)
	}
}

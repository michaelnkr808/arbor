package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	drawn := make(chan []byte)
	go func() {
		defer close(drawn)
		buf := make([]byte, 65536)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				drawn <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(60 * time.Millisecond)
	for n := 0; ; {
		select {
		case frame, open := <-drawn:
			for more := true; open && more; {
				select {
				case next, still := <-drawn:
					frame, open = append(frame, next...), still
				case <-time.After(5 * time.Millisecond):
					more = false
				}
			}
			_, _ = os.Stdout.Write(frame)
			if !open {
				return
			}
		case <-tick.C:
			n++
			fmt.Printf("\x1b7\x1b[2;%dH%d \x1b8", 90+n%2*10, n%10)
		}
	}
}

//go:build !windows

package main

import "fmt"

func run() { fmt.Println("This program runs on Windows. Use --test to render wallpapers here.") }

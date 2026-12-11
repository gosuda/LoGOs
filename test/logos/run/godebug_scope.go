// run -godebug gofsystrace=1,gofsystracelog=driver.log
// run -O=3 -godebug gofsystrace=1,gofsystracelog=driver.log

//go:build !wasip1

package main

import (
	"os"
	"strings"
)

func main() {
	if !strings.Contains(os.Getenv("GODEBUG"), "gofsystrace=1,gofsystracelog=driver.log") {
		panic("fixture did not receive -godebug")
	}
	if _, err := os.Stat("driver.log"); !os.IsNotExist(err) {
		panic("build tool received the fixture's -godebug")
	}
}

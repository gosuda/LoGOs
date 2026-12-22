package main

import (
	"os"
	"reflect"
)

type sample int

func (sample) Keep() int { return 17 }

func (sample) Spare() int { return 23 }

func fail() {
	os.Stderr.WriteString("savedreflect: fail\n")
	os.Exit(1)
}

func call17(f reflect.Value) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if !f.IsValid() || f.Kind() != reflect.Func {
		return false
	}
	out := f.Call(nil)
	return len(out) == 1 && out[0].Kind() == reflect.Int && out[0].Int() == 17
}

// TestDeadcode appends one lookup implementation per executable.
func main() {
	if len(os.Args) != 2 {
		fail()
	}
	name := os.Args[1]
	index := -1
	switch name {
	case "Keep":
		index = 0
	case "Spare":
		index = 1
	}
	if index < 0 {
		fail()
	}
	v := reflect.ValueOf(sample(0))
	if !call17(lookup(v, index, name)) {
		fail()
	}
	os.Stdout.WriteString("savedreflect: ok 17\n")
}

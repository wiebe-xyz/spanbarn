package main

import (
	"errors"
	"reflect"
	"testing"
)

type fakeCloser struct {
	name string
	log  *[]string
}

func (f fakeCloser) Close() error {
	*f.log = append(*f.log, f.name)
	return errors.New("ignored")
}

func TestClosersRunInReverseOrder(t *testing.T) {
	var log []string
	var c closers
	c.add(func() { log = append(log, "first") })
	c.addClose(fakeCloser{"second", &log})
	c.add(func() { log = append(log, "third") })
	c.run()
	if want := []string{"third", "second", "first"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("order = %v, want %v", log, want)
	}
}

func TestClosersRunWhenAStepPanics(t *testing.T) {
	var log []string
	func() {
		defer func() { _ = recover() }()
		var c closers
		defer c.run()
		c.add(func() { log = append(log, "closed") })
		panic("step failed")
	}()
	if len(log) != 1 {
		t.Fatalf("cleanup ran %d times after a panic, want 1", len(log))
	}
}

func TestClosersRunNothingWhenEmpty(t *testing.T) {
	var c closers
	c.run()
}

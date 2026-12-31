package main

import (
	"context"
	"testing"
	"time"
)

func TestMessengerRunLifetimeCancelsBeforePoolClose(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	borrowed := make(chan struct{})
	released := make(chan struct{})
	poolClosed := make(chan bool, 1)
	ctx, closeRun := messengerRunLifetime(parent, func() {
		// Simulate the pool waiting for a long-lived LISTEN acquisition.
		select {
		case <-released:
			poolClosed <- true
		case <-time.After(time.Second):
			poolClosed <- false
		}
	})
	go func() {
		close(borrowed)
		<-ctx.Done()
		close(released)
	}()
	<-borrowed
	closeRun() // startup failure returns while the parent remains live
	if !<-poolClosed || ctx.Err() != context.Canceled || parent.Err() != nil {
		t.Fatal("run did not release its worker before closing the pool")
	}
}

func TestMessengerRunLifetimeInheritsParentCancellation(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	closed := false
	ctx, closeRun := messengerRunLifetime(parent, func() { closed = true })
	cancelParent()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("worker context did not inherit cancellation")
	}
	closeRun()
	if !closed || ctx.Err() != context.Canceled {
		t.Fatal("pool cleanup was not called")
	}
}

package coldmoon

import (
	"testing"
	"time"
)

func TestAtomicsWaitIsReleasedByNotify(t *testing.T) {
	agent := NewAgent()
	InitializeConstants()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	shared := AllocateSharedArrayBuffer(agent, realm.Intrinsics.SharedArrayBufferConstructor, 4, 0)
	typedArray := TypedArrayCreate(agent, TypedArrayNameInt32, realm.Intrinsics.Int32ArrayPrototype)
	initialized := InitializeTypedArrayFromArrayBuffer(
		agent,
		typedArray,
		NewArrayBufferLike(shared),
		UndefinedValue,
		UndefinedValue,
	)
	if initialized.IsAbrupt() {
		t.Fatal("initialize Int32Array over SharedArrayBuffer")
	}

	location := atomicWaitLocation{block: typedArray.ViewedArrayBuffer.Data(), byteIndex: 0}
	queued := make(chan struct{}, 1)
	atomicsWaiters.Lock()
	prevHook := atomicsWaiters.onWaiterQueued
	atomicsWaiters.onWaiterQueued = func(loc atomicWaitLocation) {
		if loc == location {
			select {
			case queued <- struct{}{}:
			default:
			}
		}
	}
	atomicsWaiters.Unlock()
	defer func() {
		atomicsWaiters.Lock()
		atomicsWaiters.onWaiterQueued = prevHook
		atomicsWaiters.Unlock()
	}()

	result := make(chan CompletionValue, 1)
	go func() {
		result <- atomicWaitOperation(
			agent,
			typedArray.ToValue(),
			NewNumberValue(0),
			NewNumberValue(0),
			NewNumberValue(5_000),
		)
	}()

	select {
	case <-queued:
	case <-time.After(2 * time.Second):
		t.Fatal("Atomics.wait did not enter its waiter queue")
	}

	notified := atomicNotifyOperation(
		agent,
		typedArray.ToValue(),
		NewNumberValue(0),
		NewNumberValue(1),
	)
	if notified.IsAbrupt() || notified.Data().String() != "1" {
		t.Fatalf("Atomics.notify result = %v, want 1", notified.Data())
	}

	select {
	case completion := <-result:
		if completion.IsAbrupt() || completion.Data().String() != "ok" {
			t.Fatalf("Atomics.wait result = %v, want ok", completion.Data())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Atomics.wait was not released by Atomics.notify")
	}
}

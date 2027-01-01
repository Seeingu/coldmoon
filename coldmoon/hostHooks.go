package coldmoon

// 19.2.1.2
func HostEnsureCanCompileStrings(realm *Realm) {
}

// 9.5.2
func HostMakeJobCallback(callback ObjectType) *JobCallback {
	return &JobCallback{
		Callback:    callback,
		HostDefined: nil,
	}
}

type PromiseRejectionTrackerOperation int

const (
	PromiseRejectionTrackerOperationReject PromiseRejectionTrackerOperation = iota
	PromiseRejectionTrackerOperationHandle
)

// 9.5.5
func HostEnqueuePromiseJob(agent *Agent, job *Job, realm *Realm) {
	agent.Scheduler.EnqueuePromiseJob(job, realm)
}

func HostPromiseRejectionTracker(promise *PromiseObject, operation PromiseRejectionTrackerOperation) {
	// The default host does not report promise rejection lifecycle events.
}

func HostCallJobCallback(callback *JobCallback, this Value, arguments []Value) CompletionValue {
	Assert(IsCallable(callback.Callback.ToValue()))
	return callback.Callback.Call(this, arguments)
}

type ResizeArrayBufferHandled int

const (
	ResizeArrayBufferHandledHandled ResizeArrayBufferHandled = iota
	ResizeArrayBufferHandledUnhandled
)

func HostResizeArrayBuffer(buffer *ArrayBufferLike, newByteLength JSInt) ResizeArrayBufferHandled {
	return ResizeArrayBufferHandledUnhandled
}

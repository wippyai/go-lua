package lua

import "sync"

// SpawnRequest is yielded by coroutine.spawn to signal the scheduler
type SpawnRequest struct {
	Fn *LFunction
}

func (s *SpawnRequest) String() string   { return "spawn-request" }
func (s *SpawnRequest) Type() LValueType { return LTUserData }

var spawnRequestPool = sync.Pool{
	New: func() any {
		return &SpawnRequest{}
	},
}

// ReleaseSpawnRequest returns a SpawnRequest to the pool.
func ReleaseSpawnRequest(sr *SpawnRequest) {
	sr.Fn = nil
	spawnRequestPool.Put(sr)
}

func OpenCoroutine(L *LState) int {
	mod := L.RegisterGoModule(CoroutineLibName, coFuncs).(*LTable)
	L.Push(mod)
	return 1
}

var coFuncs = map[string]LGoFunc{
	"create":  coCreate,
	"yield":   coYield,
	"resume":  coResume,
	"running": coRunning,
	"status":  coStatus,
	"wrap":    coWrap,
	"spawn":   coSpawn,
}

func coSpawn(L *LState) int {
	fn := L.CheckFunction(1)
	req := spawnRequestPool.Get().(*SpawnRequest)
	req.Fn = fn
	L.Push(req)
	return -1 // yield with the SpawnRequest
}

func coCreate(L *LState) int {
	frame := callFrame{LocalBase: 1, NRet: MultRet}
	switch fn := L.Get(1).(type) {
	case *LFunction:
		frame.Fn = fn
	case LGoFunc:
		frame.GoFunc = fn
	default:
		L.TypeError(1, LTFunction)
		return 0
	}
	newthread := L.NewThreadWithContext(L.ctx)
	newthread.stack.Push(frame)
	L.Push(newthread)
	return 1
}

func coYield(L *LState) int {
	return -2 // -2 signals user yield (vs -1 for system yield)
}

func coResume(L *LState) int {
	return resumeCoroutine(L, false)
}

func resumeCoroutine(L *LState, wrapped bool) int {
	th := L.CheckThread(1)
	if L.activeThread(th) {
		msg := "can not resume a running thread"
		if wrapped {
			L.RaiseError(msg)
			return 0
		}
		L.Push(LFalse)
		L.Push(LString(msg))
		return 2
	}
	if th.Dead {
		msg := "can not resume a dead thread"
		if wrapped {
			L.RaiseError(msg)
			return 0
		}
		L.Push(LFalse)
		L.Push(LString(msg))
		return 2
	}
	th.Parent = L
	L.G.CurrentThread = th
	if !th.isStarted() {
		cf := th.stack.Last()
		th.currentFrame = cf
		th.SetTop(0)
		nargs := L.GetTop() - 1
		L.XMoveTo(th, nargs)
		cf.NArgs = int16(nargs)
		th.initCallFrame(cf)
		th.Panic = panicWithoutTraceback
	} else {
		nargs := L.GetTop() - 1
		L.XMoveTo(th, nargs)
	}
	top := L.GetTop()
	th.adjustResumeResults()
	th.yieldState = yieldNone
	runCoroutineChild(L, th, nil, wrapped)
	if th.yieldState != yieldSystem || L.Parent == nil {
		return L.GetTop() - top
	}
	return coResumePropagate(L, th, top)
}

// Only coroutine.resume and wrap forward a child's system yield to the
// parent's resumer. Explicit Go Resume calls own their child's yield.
func runCoroutineChild(parent, child *LState, failure LValue, wrapped bool) {
	if parent.yieldBarrier != allowYields && parent.Parent != nil {
		saved := child.yieldBarrier
		child.yieldBarrier = blockSystemYields
		defer func() { child.yieldBarrier = saved }()
	}
	parent.runChild(child, failure, wrapped)
}

// Only the VM uses this context type to forward a suspended host operation.
type forwardedSystemYield *LState

// A forwarded operation whose child was resumed independently or closed.
type staleForwardedYield bool // true when coroutine.wrap should raise

func (th *LState) invalidateForwardedYield() {
	if ext := th.forwardedTo; ext != nil {
		ext.Continuation = coResumeContinuation
		ext.ContinuationCtx = staleForwardedYield(th.wrapped)
		th.forwardedTo = nil
	}
}

// A forwarded yield belongs to the child that issued it. Re-enter that child
// through the normal resume continuation so its own protected calls run first.
func forwardResumeError(parent *LState, failure LValue) bool {
	ext := parent.getFrameExt(parent.currentFrame)
	if ext == nil {
		return false
	}
	if _, stale := ext.ContinuationCtx.(staleForwardedYield); stale {
		// The continuation reports the stale operation to its own Lua caller.
		return true
	}
	child, ok := ext.ContinuationCtx.(forwardedSystemYield)
	if !ok {
		return false
	}
	ext.Continuation = func(l *LState, _ any, _ ResumeState) int {
		return resumeForwardedChild(l, child, failure)
	}
	return true
}

// coResumePropagate handles system yield propagation through a coroutine boundary.
// Called only when the inner thread yielded via a Go function returning -1
// (not coroutine.yield) and this coroutine has a parent to propagate to.
func coResumePropagate(L *LState, th *LState, top int) int {
	// switchToParentThread already moved yield values to L's stack.
	// For non-wrapped threads it also pushed LTrue before the values.
	// Extract the raw yield values.
	yieldStart := top + 1
	if !th.wrapped {
		yieldStart++ // skip LTrue from switchToParentThread
	}
	nvals := L.GetTop() - yieldStart + 1

	// Transfer yield values to parent thread. For non-wrapped outer coroutines,
	// Resume expects [LTrue, val1, val2, ...] on the parent's stack.
	parent := L.Parent
	if !L.wrapped {
		parent.Push(LTrue)
	}
	for i := 0; i < nvals; i++ {
		parent.Push(L.Get(yieldStart + i))
	}

	// Clear our stack so resume values land cleanly.
	L.SetTop(0)

	// Perform the thread switch manually to preserve the current frame.
	// Unlike switchToParentThread, we do NOT pop the frame — the continuation
	// installed below needs it to survive for the next resume.
	L.G.CurrentThread = parent
	L.Parent = nil
	L.yieldState = yieldSystem

	// Install continuation so the next resume re-enters the inner thread.
	ext := L.setFrameExt(L.currentFrame)
	ext.Continuation = coResumeContinuation
	ext.ContinuationCtx = forwardedSystemYield(th)
	th.forwardedTo = ext

	// callGFunction checks L.yieldState and skips switchToParentThread when set,
	// preserving the frame on the stack.
	return -1
}

// coResumeContinuation re-resumes the inner thread after a system yield was
// propagated through this coroutine boundary. Resume values are on L's stack.
func coResumeContinuation(L *LState, ctx interface{}, _ ResumeState) int {
	if wrapped, stale := ctx.(staleForwardedYield); stale {
		const message = "forwarded coroutine operation is no longer pending"
		if wrapped {
			L.RaiseError(message)
			return 0
		}
		L.Push(LFalse)
		L.Push(LString(message))
		return 2
	}
	return resumeForwardedChild(L, ctx.(forwardedSystemYield), nil)
}

func resumeForwardedChild(L *LState, th *LState, failure LValue) int {
	// This continuation is consuming its own operation. A separate resume
	// would invalidate it when entering runChild.
	th.forwardedTo = nil
	th.Parent = L
	L.G.CurrentThread = th
	nargs := L.GetTop()
	L.XMoveTo(th, nargs)
	th.adjustResumeResults()
	th.yieldState = yieldNone

	top := L.GetTop()
	runCoroutineChild(L, th, failure, th.wrapped)
	if th.yieldState != yieldSystem || L.Parent == nil {
		return L.GetTop() - top
	}
	return coResumePropagate(L, th, top)
}

func coRunning(L *LState) int {
	L.Push(L)
	L.Push(LBool(L == L.G.MainThread))
	return 2
}

func coStatus(L *LState) int {
	L.Push(LString(L.Status(L.CheckThread(1))))
	return 1
}

func wrapaux(L *LState) int {
	L.Insert(L.ToThread(UpvalueIndex(1)), 1)
	return resumeCoroutine(L, true)
}

func coWrap(L *LState) int {
	coCreate(L)
	v := L.Get(L.GetTop())
	L.Pop(1)
	L.Push(L.NewClosure(wrapaux, v))
	return 1
}

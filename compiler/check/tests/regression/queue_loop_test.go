package regression

import (
	"testing"

	"github.com/wippyai/go-lua/types/typ"
)

func TestQueueLoopConverges(t *testing.T) {
	result := checkWithin(t, `
local start_next

local function start(state, entry)
    state.busy = true
end

start_next = function(state)
    while not state.busy and #state.queue > 0 do
        local entry = table.remove(state.queue, 1)
        start(state, entry)
    end
end

local function reject_queued(state)
    state.queue = {}
end

local function run(next_event)
    local state = { busy = false, queue = {}, draining = false }
    while true do
        local ev = next_event()
        if not ev then break end
        if ev == "push" then
            state.queue[#state.queue + 1] = { op = ev }
        elseif ev == "cancel" then
            state.draining = true
            reject_queued(state)
            state.busy = false
            start_next(state)
        end
    end
end

return { run = run }
`)
	if len(result.Session.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", result.Session.Diagnostics)
	}
	run := exportedField(t, result, "run")
	if _, ok := run.(*typ.Function); !ok {
		t.Fatalf("run = %v, want function", run)
	}
}

func TestCounterAcrossCallbacks(t *testing.T) {
	result := checkWithin(t, `
local function run(call)
    local calls = 0
    call(function() calls = calls + 1 end)
    assert(calls == 1)
    call(function() calls = calls + 1 end)
    assert(calls == 2)
end
return {run = run}
`)
	if len(result.Session.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", result.Session.Diagnostics)
	}
}

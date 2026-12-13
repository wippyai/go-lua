package lua

import (
	"strings"
	"testing"
)

func TestGmatchFirstResultAllocationIsIndependentOfTail(t *testing.T) {
	l := NewState()
	defer l.Close()
	if err := l.DoString("return function() return string.gmatch(subject, '%a+')() end"); err != nil {
		t.Fatal(err)
	}
	call := P{Fn: l.Get(-1), NRet: 1, Protect: true}
	l.Pop(1)
	firstCost := func(words int) float64 {
		l.SetGlobal("subject", LString(strings.Repeat("word ", words)))
		return testing.AllocsPerRun(20, func() {
			if err := l.CallByParam(call); err != nil {
				t.Fatal(err)
			}
			if result := l.Get(-1); result != LString("word") {
				t.Fatalf("first match = %v", result)
			}
			l.Pop(1)
		})
	}
	short, long := firstCost(4), firstCost(256)
	if long > short+2 {
		t.Fatalf("first result used %.0f allocations for 4 words and %.0f for 256", short, long)
	}
}

func BenchmarkGmatchConsumption(b *testing.B) {
	for _, tc := range []struct{ name, source string }{
		{"first", "return function() return string.gmatch(subject, '%a+')() end"},
		{"all", "return function() local n=0; for word in string.gmatch(subject, '%a+') do n=n+1 end; return n end"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			l := NewState()
			defer l.Close()
			l.SetGlobal("subject", LString(strings.Repeat("word ", 256)))
			if err := l.DoString(tc.source); err != nil {
				b.Fatal(err)
			}
			fn := l.Get(-1)
			l.Pop(1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := l.CallByParam(P{Fn: fn, NRet: 1, Protect: true}); err != nil {
					b.Fatal(err)
				}
				l.Pop(1)
			}
		})
	}
}

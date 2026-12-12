package lua

import "testing"

// Checked against Lua 5.3 and 5.4.
func TestMathAtanQuadrant(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
local function near(a,b) assert(math.abs(a-b)<1e-12) end
local pi = math.pi
near(math.atan(1), pi/4)
near(math.atan(1,nil), pi/4)
near(math.atan(1,-1), 3*pi/4)
near(math.atan(-1,-1), -3*pi/4)
near(math.atan(1,0), pi/2)
near(math.atan(0.0,-1), pi)
near(math.atan(-0.0,-1), -pi)
near(math.atan(1,"-1"), 3*pi/4)
assert(not pcall(math.atan,1,false))
`); err != nil {
		t.Fatal(err)
	}
}

func TestMathLogBase(t *testing.T) {
	L := NewState()
	defer L.Close()
	if err := L.DoString(`
local function near(a,b) assert(math.abs(a-b)<1e-12) end
near(math.log(2),0.6931471805599453)
near(math.log(2,nil),math.log(2))
assert(math.log(8,2)==3)
near(math.log(1000,10),3)
near(math.log(81,3),4)
near(math.log(8,0.5),-3)
near(math.log(8,"2"),3)
assert(math.log(8,1)==math.huge)
local bad = math.log(8,-1)
assert(bad~=bad)
assert(not pcall(math.log,8,{}))
`); err != nil {
		t.Fatal(err)
	}
}

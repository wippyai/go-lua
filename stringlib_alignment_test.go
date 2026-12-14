package lua

import "testing"

func TestBinaryAlignment(t *testing.T) {
	for name, script := range map[string]string{
		"layout": `
			local f="<!4BI4"
			local data=string.char(7,0,0,0,4,3,2,1)
			assert(string.pack(f,7,0x01020304)==data and string.packsize(f)==8)
			local a,b,p=string.unpack(f,data)
			assert(a==7 and b==0x01020304 and p==9)
			assert(string.packsize("BI4")==5)
			assert(string.packsize("!2BI4!1BI4")==11)
			assert(string.packsize("!4Bc3I4")==8)
			assert(string.packsize("!Bd")==16)
			assert(string.packsize("!4BI8")==12)
			assert(string.packsize("!2BI3")==5)
			`,
		"alignment only": `
			local f=">!4BXI4B"
			local s=string.char(1,0,0,0,2)
			assert(string.pack(f,1,2)==s and string.packsize(f)==5)
			local a,b,p=string.unpack(f,s)
			assert(a==1 and b==2 and p==6)
			assert(string.packsize("!4BXs4")==4)
			assert(string.packsize("!4BXx")==1)
			assert(not pcall(string.unpack,"!4BXI4","a"))
			assert(not pcall(string.unpack,"x",""))
			`,
		"prefix": `
			local f=">!4Bs2f"
			local s=string.pack(f,1,"x",1)
			assert(s==string.char(1,0,0,1,120,0,0,0,63,128,0,0))
			local a,b,c,p=string.unpack(f,s)
			assert(a==1 and b=="x" and c==1 and p==13)
			`,
		"offset": `
			local data=string.char(9,8,7,6,1,2,3,4)
			for _,i in ipairs({2,-7}) do
			 local a,p=string.unpack(">!4I4",data,i)
			 assert(a==0x01020304 and p==9)
			end
			assert(string.unpack("B",data,0)==9)
			assert(string.unpack("B",data,-9)==9)
			assert(not pcall(string.unpack,"",data,10))
			`,
		"invalid": `
			for _,f in ipairs({"!0","!17","!4I3","!3I4","X","Xz","Xc2","X I4","XI17","X!4","XX"}) do
			assert(not pcall(string.packsize,f),f)
			assert(not pcall(string.pack,f,1,2),f)
			assert(not pcall(string.unpack,f,string.rep("a",20)),f)
			end
			`,
	} {
		t.Run(name, func(t *testing.T) {
			l := NewState()
			defer l.Close()
			if e := l.DoString(script); e != nil {
				t.Fatal(e)
			}
		})
	}
}

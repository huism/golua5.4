local op = {}
op.idiv = 1 // 2
op.mod = 3 % 4
op.pow = 2 ^ 3
op.bor = 5 | 6
op.band = 7 & 8
op.xor = 9 ~ 10
op.shl = 1 << 2
op.shr = 32 >> 2
op.concat = "a" .. "b"
op.eq = 1 == 1
op.le = 1 <= 2
op.ge = 2 >= 1
op.ne = 1 ~= 2
op.lt = 1 < 2
op.gt = 2 > 1
op.len = #"abc"
op.not = not true
op.varargs = select("#", ...)
return op

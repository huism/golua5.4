-- bytes >= 128, NUL and control characters at various positions
local é = "\xc3\xa9"
local s = "ÿþ\x01\x7f\0"

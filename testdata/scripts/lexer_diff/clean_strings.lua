local s1 = "plain"
local s2 = 'single'
local s3 = "esc: \a\b\f\n\r\t\v\\\"\'"
local s4 = "\x41\x7a\xff"
local s5 = "\65\12\0"
local s6 = "cont\
inued"
local s7 = "zap\z
     skipped"
local s8 = "\u{41}\u{1F600}"
local s9 = "a" "b" "c"
return s1..s2..s3..s4..s5..s6..s7..s8..s9

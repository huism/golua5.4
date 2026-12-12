-- short-string escapes and content
local s1 = "plain"
local s2 = 'single'
local s3 = "escapes: \a\b\f\n\r\t\v\\\"\'"
local s4 = "\x41\x7a\xff\x00"
local s5 = "\65\12\0"
local s6 = "continued here" ...
local s7 = "nul\0embedded"
local s8 = "\u{41}\u{1F600}\u{110000}\u{7FFFFFFF}\u{D800}"
local s9 = "zap\z
   skips lines"
local s10 = "bin\1\xc3\xa9\x01\x7f"

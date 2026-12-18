-- p35: loadfile errfile renderings for the reachable rare errnos — the
-- KI-032 closure battery (2026-12-18). Read-only arms: the fixtures come
-- from the battery set (fl.lua regular file, sub/ directory) and a 300-char
-- component exceeds NAME_MAX without creating anything. The ELOOP and
-- permission arms live in the loader unit battery (t.TempDir fixtures:
-- symlink loop, chmod 0) — the battery channel stays write-free.
-- Official capture: reference build 5.4.9 on the host glibc (C strerror(3)
-- strings, probe-verified 2026-12-18).
print(loadfile(string.rep("a", 300))) -- ENAMETOOLONG: File name too long
print(loadfile("fl.lua/x"))           -- ENOTDIR: Not a directory
print(loadfile("sub"))                -- EISDIR: Is a directory (read arm)
print(loadfile("no_such_p35"))        -- ENOENT: No such file or directory
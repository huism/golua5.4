-- os.exit argument validation: every failing form RAISES before the exit, so
-- pcall catches it and the probe is in-process safe. A SUCCESSFUL os.exit
-- terminates the process (pcall cannot catch a clean exit), so the exit-code
-- channel is pinned by the differential's subprocess re-exec instead — see
-- tests/differential/os_lib_diff_test.go. The boolean-status and arg2-lua_close
-- arms are likewise subprocess-only.
print(pcall(os.exit, "x"))    -- number expected, got string
print(pcall(os.exit, {}))     -- number expected, got table
print(pcall(os.exit, 1.5))    -- number has no integer representation
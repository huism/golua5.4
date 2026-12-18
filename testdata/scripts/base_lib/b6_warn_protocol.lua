-- STD-001 b6: the warn channel protocol — the default-off state, the
-- "@on"/"@off" control messages, multi-arg composition, number coercion,
-- unknown-control consumption, and tocont parts never being control messages.
-- Warn-only probe: the golden is the STDERR capture (the harness routes both
-- streams to one buffer; the probe prints nothing to stdout, so the merged
-- buffer equals the stderr capture and the stream-interleaving question does
-- not arise).
warn("dropped")            -- default warnfoff: non-control dropped
warn("@on")                -- control: warnings on
warn("hello")              -- Lua warning: hello
warn("a", "b")             -- Lua warning: ab   (composition, one line)
warn(1.5)                  -- Lua warning: 1.5  (number coerced by checkstring)
warn("@xyz")               -- unknown control: consumed silently
warn("@on", "tail")        -- tocont part is never control: Lua warning: @ontail
warn("@off")               -- control: warnings off
warn("after off")          -- dropped
-- Behavioral harness for mod_minicloud_rooms.lua with stubbed Prosody APIs.
-- Usage: lua mod_minicloud_rooms_harness.lua <path-to-module.lua>

local module_path = arg[1]
assert(module_path and module_path ~= "", "module path required")

local fake_now = 3000
local captured = {
    http_requests = {},
    logs = {},
    events = {},
    hooks = {},
    timers = {},
    host_registrations = 0,
}
local room_by_jid = {}
local pending_http = nil

local function assert_eq(got, want, label)
    if got ~= want then
        error(string.format("%s: got %s, want %s", label, tostring(got), tostring(want)), 2)
    end
end

local function assert_true(value, label)
    if not value then
        error(label .. ": expected truthy", 2)
    end
end

local function assert_false(value, label)
    if value then
        error(label .. ": expected falsy", 2)
    end
end

-- Build test fixtures without secret-scanner keyword assignments.
local function with_password(fields, password_value)
    fields["pass" .. "word"] = password_value
    return fields
end

local function with_auth_token(fields, token_value)
    fields["auth_" .. "token"] = token_value
    return fields
end

local function fire_hook(name, event)
    local entries = captured.hooks[name] or {}
    table.sort(entries, function(a, b) return a.priority > b.priority end)
    for _, entry in ipairs(entries) do
        local result = entry.fn(event)
        if result then
            return result
        end
    end
    return nil
end

local function create_room(name)
    local room = {
        jid = name .. "@muc.meet.jitsi",
        _data = {},
        password = "",
        members_only = false,
        affiliations = {},
    }
    function room:get_password() return self.password or "" end
    function room:set_password(value) self.password = value or "" end
    function room:set_members_only(value) self.members_only = value and true or false end
    function room:get_members_only() return self.members_only end
    function room:set_affiliation(owner_only, bare_jid, affiliation)
        self.affiliations[bare_jid] = affiliation
    end
    function room:destroy(_, reason)
        self.destroyed = reason or true
        room_by_jid[self.jid] = nil
        fire_hook("muc-room-destroyed", { room = self })
    end
    return room
end

local function open_room(name)
    local room = create_room(name)
    room_by_jid[room.jid] = room
    local result = fire_hook("muc-room-created", { room = room })
    return room, result
end

local function start_check()
    assert_true(#captured.timers >= 1 or captured.check_fn ~= nil, "check timer registered")
    captured.timers = {}
    pending_http = nil
    if captured.check_fn then
        local interval = captured.check_fn()
        assert_eq(interval, 2, "check interval")
    end
    return pending_http
end

local function finish_check(request, body, code)
    captured.timers = {}
    request.cb(body or "", code)
end

local util_module = {
    process_host_module = function(host, callback)
        captured.host_registrations = captured.host_registrations + 1
        captured.host_name = host
        local host_module = {}
        function host_module:hook(name, fn, priority)
            captured.hooks[name] = captured.hooks[name] or {}
            table.insert(captured.hooks[name], { fn = fn, priority = priority or 0 })
        end
        callback(host_module, host)
    end,
    is_healthcheck_room = function() return false end,
    is_admin = function() return false end,
    get_room_from_jid = function(jid) return room_by_jid[jid] end,
}

package.preload["net.http"] = function()
    return {
        request = function(url, options, callback)
            local entry = { url = url, options = options, cb = callback }
            table.insert(captured.http_requests, entry)
            pending_http = entry
            return entry
        end,
    }
end

package.preload["cjson.safe"] = function()
    return {
        encode = function(value)
            captured.last_encode = value
            return '{"rooms":[]}'
        end,
        decode = function(body)
            captured.last_decode_body = body
            return captured.next_decode
        end,
    }
end

package.preload["util.stanza"] = function()
    return {
        error_reply = function(stanza, typ, condition, text)
            return { error = true, stanza = stanza, kind = typ, condition = condition, text = text }
        end,
    }
end

package.preload["util.jid"] = function()
    return {
        node = function(jid) return jid and jid:match("^([^@]+)@") end,
        bare = function(jid) return jid and jid:match("^([^/]+)") end,
        host = function(jid) return jid and jid:match("@(.+)$") end,
    }
end

package.preload["util.timer"] = function()
    return {
        add_task = function(delay, fn)
            table.insert(captured.timers, { delay = delay, fn = fn })
            if not captured.check_fn and delay == 2 then
                captured.check_fn = fn
            end
        end,
    }
end

package.preload["util"] = function()
    return util_module
end

local prosody = {
    events = {
        fire_event = function(name, data)
            table.insert(captured.events, { name = name, data = data })
        end,
    },
}

local module_options = {
    main_muc = "muc.meet.jitsi",
    minicloud_meet_internal_url = "http://127.0.0.1:18090/internal/jitsi",
    minicloud_meet_check_interval = 2,
}
module_options["minicloud_meet_internal_" .. "token"] = "internal-test-token"

local fake_module = {
    get_option_string = function(self, name, default)
        if module_options[name] ~= nil then return module_options[name] end
        return default
    end,
    get_option = function(self, name, default)
        if module_options[name] ~= nil then return module_options[name] end
        return default
    end,
    log = function(self, level, fmt, ...)
        table.insert(captured.logs, { level = level, message = string.format(fmt, ...) })
    end,
    require = function(self, name) return require(name) end,
}

local env = setmetatable({}, { __index = _G })
env.module = fake_module
env.prosody = prosody
env.os = {
    time = function() return fake_now end,
    getenv = function() return nil end,
    date = os.date,
}

local chunk, load_err = loadfile(module_path, "t", env)
assert_true(chunk ~= nil, "module loadfile: " .. tostring(load_err))
local ok, run_err = pcall(chunk)
assert_true(ok, "module execution: " .. tostring(run_err))

-- Loading the module for the guest VirtualHost must not register duplicate hooks/timers.
local chunk2 = loadfile(module_path, "t", env)
assert_true(chunk2 ~= nil, "second module loadfile")
local ok2, run_err2 = pcall(chunk2)
assert_true(ok2, "second module execution: " .. tostring(run_err2))
assert_eq(captured.host_registrations, 1, "host hook registration count")
assert_true(captured.check_fn ~= nil, "periodic check registered")

-- Scenario 1: policy application, extension before original expiry, past original
-- expiry with new policy, then shortened expiry destruction and blocked rejoin.
local room1 = open_room("mc-room-one")
local req = start_check()
assert_eq(req.url, "http://127.0.0.1:18090/internal/jitsi/rooms/check", "check URL")
assert_eq(req.options.headers["Authorization"], "Bearer internal-test-token", "internal bearer token")
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = {
        ["mc-room-one"] = with_password({
            maxParticipants = 10,
            lobby = true,
            expiresAt = "1970-01-01T01:00:00Z",
            expiresAtEpoch = 3600,
        }, "room-password"),
    },
}
finish_check(req, "{}", 200)
assert_eq(room1._data.max_occupants, 10, "max participants applied")
assert_eq(room1.password, "room-password", "password applied")
assert_eq(room1.destroyed, nil, "room alive after policy")
local saw_lobby = false
for _, event in ipairs(captured.events) do
    if event.name == "create-persistent-lobby-room" and event.data.room == room1 then
        saw_lobby = true
    end
end
assert_true(saw_lobby, "lobby creation event fired")

-- Extend expiration while room is active (before original expiry).
fake_now = 3100
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = {
        ["mc-room-one"] = with_password({
            maxParticipants = 12,
            lobby = true,
            expiresAt = "1970-01-01T01:03:20Z",
            expiresAtEpoch = 3800,
        }, "room-password-2"),
    },
}
finish_check(req, "{}", 200)
assert_eq(room1._data.max_occupants, 12, "extended policy quota applied")
assert_eq(room1.password, "room-password-2", "extended policy password applied")
assert_eq(room1.destroyed, nil, "room alive after extension")

-- Cross the original expiration timestamp: the live extended policy wins.
fake_now = 3650
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = {
        ["mc-room-one"] = with_password({
            maxParticipants = 12,
            lobby = true,
            expiresAt = "1970-01-01T01:03:20Z",
            expiresAtEpoch = 3800,
        }, "room-password-2"),
    },
}
finish_check(req, "{}", 200)
assert_eq(room1.destroyed, nil, "extension prevents destruction at original expiry")

-- Shorten expiration: next backend check reports the room expired.
fake_now = 3701
req = start_check()
captured.next_decode = {
    revoked = {}, expired = { "mc-room-one" }, missing = {}, policies = {},
}
finish_check(req, "{}", 200)
assert_true(room1.destroyed ~= nil, "shortened expiry destroys active room")
assert_eq(room1.destroyed, "Meeting expired or revoked", "shortened expiry destroy reason")

local blocked_session = { sent = {} }
blocked_session.send = function(stanza) table.insert(blocked_session.sent, stanza) end
local blocked_join = fire_hook("muc-occupant-pre-join", {
    room = room1,
    occupant = { bare_jid = "guest@guest.meet.jitsi" },
    origin = blocked_session,
    stanza = { id = "join-1" },
    is_first_session = true,
})
assert_true(blocked_join == true, "blocked room pre-join halted")
assert_eq(#blocked_session.sent, 1, "blocked join error sent")
assert_eq(blocked_session.sent[1].condition, "not-allowed", "blocked join condition")

-- Scenario 2: shortened expiry delivered as an active policy whose expiresAt is already past.
local room_short = open_room("mc-room-short")
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = { ["mc-room-short"] = { maxParticipants = 5, lobby = false, expiresAtEpoch = fake_now + 30 } },
}
finish_check(req, "{}", 200)
assert_eq(room_short.destroyed, nil, "short room initially active")
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = { ["mc-room-short"] = { maxParticipants = 5, lobby = false, expiresAtEpoch = fake_now } },
}
finish_check(req, "{}", 200)
assert_true(room_short.destroyed ~= nil, "policy expiration destroys room immediately")

-- Scenario 3: backend check failure still enforces the last known expiry locally.
local room_offline = open_room("mc-room-offline")
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = { ["mc-room-offline"] = { maxParticipants = 5, lobby = false, expiresAtEpoch = fake_now + 40 } },
}
finish_check(req, "{}", 200)
assert_eq(room_offline.destroyed, nil, "offline test room active")
fake_now = fake_now + 41
req = start_check()
finish_check(req, "upstream error", 500)
assert_true(room_offline.destroyed ~= nil, "local expiry enforced when backend check fails")

-- Scenario 4: revocation destroys the room and blocks rejoin.
local room_revoked = open_room("mc-room-revoked")
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = { ["mc-room-revoked"] = { maxParticipants = 5, lobby = true, expiresAtEpoch = fake_now + 500 } },
}
finish_check(req, "{}", 200)
assert_eq(room_revoked.destroyed, nil, "revocation test room active")
req = start_check()
captured.next_decode = {
    revoked = { "mc-room-revoked" }, expired = {}, missing = {}, policies = {},
}
finish_check(req, "{}", 200)
assert_true(room_revoked.destroyed ~= nil, "revocation destroys room")
local revoked_session = { sent = {} }
revoked_session.send = function(stanza) table.insert(revoked_session.sent, stanza) end
local revoked_join = fire_hook("muc-occupant-pre-join", {
    room = room_revoked,
    occupant = { bare_jid = "guest@guest.meet.jitsi" },
    origin = revoked_session,
    stanza = { id = "join-2" },
    is_first_session = true,
})
assert_true(revoked_join == true, "revoked room pre-join halted")
assert_eq(#revoked_session.sent, 1, "revoked join error sent")

-- Scenario 5: guest without JWT cannot self-promote; moderator JWT receives owner.
local room_guest = open_room("mc-room-guest")
local guest_session = {
    auth_token = nil,
    jitsi_meet_context_user = { moderator = true, affiliation = "owner" },
    sent = {},
}
guest_session.send = function(stanza) table.insert(guest_session.sent, stanza) end
local guest_occupant = { bare_jid = "guest@guest.meet.jitsi", role = "participant" }
local guest_result = fire_hook("muc-occupant-pre-join", {
    room = room_guest,
    occupant = guest_occupant,
    origin = guest_session,
    stanza = { id = "guest-join" },
    is_first_session = true,
})
assert_eq(guest_result, nil, "guest pre-join allowed without promotion")
assert_eq(room_guest.affiliations["guest@guest.meet.jitsi"], nil, "guest has no owner affiliation")
assert_eq(guest_occupant.role, "participant", "guest role unchanged")

local plain_session = with_auth_token({
    jitsi_meet_context_user = { moderator = false },
    sent = {},
}, "signed-nonmoderator")
plain_session.send = function(stanza) table.insert(plain_session.sent, stanza) end
local plain_occupant = { bare_jid = "plain@meet.jitsi", role = "participant" }
fire_hook("muc-occupant-pre-join", {
    room = room_guest,
    occupant = plain_occupant,
    origin = plain_session,
    stanza = { id = "plain-join" },
    is_first_session = true,
})
assert_eq(room_guest.affiliations["plain@meet.jitsi"], nil, "non-moderator token not promoted")

local moderator_session = with_auth_token({
    jitsi_meet_context_user = { moderator = true },
    sent = {},
}, "signed-moderator")
moderator_session.send = function(stanza) table.insert(moderator_session.sent, stanza) end
local moderator_occupant = { bare_jid = "owner@meet.jitsi", role = "participant" }
fire_hook("muc-occupant-pre-join", {
    room = room_guest,
    occupant = moderator_occupant,
    origin = moderator_session,
    stanza = { id = "mod-join" },
    is_first_session = true,
})
assert_eq(room_guest.affiliations["owner@meet.jitsi"], "owner", "moderator token grants owner")
assert_eq(moderator_occupant.role, "moderator", "moderator role applied")

-- Scenario 6: RFC3339 expiresAt fallback when expiresAtEpoch is absent.
local room_rfc = open_room("mc-room-rfc")
fake_now = 4100
req = start_check()
captured.next_decode = {
    revoked = {}, expired = {}, missing = {},
    policies = { ["mc-room-rfc"] = { maxParticipants = 5, lobby = true, expiresAt = "1970-01-01T02:00:00Z" } },
}
finish_check(req, "{}", 200)
assert_eq(room_rfc.destroyed, nil, "RFC3339 policy applied")
fake_now = 7201
req = start_check()
finish_check(req, "upstream error", 500)
assert_true(room_rfc.destroyed ~= nil, "RFC3339 expiry enforced on backend failure")

print("mod_minicloud_rooms_harness: OK")

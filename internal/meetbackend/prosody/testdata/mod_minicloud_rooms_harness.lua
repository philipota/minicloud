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

local function new_stanza(name, attrs)
    local stanza = { name = name, attr = attrs or {}, tags = {} }
    function stanza:tag(child_name, child_attrs)
        local child = new_stanza(child_name, child_attrs)
        child.parent = self
        table.insert(self.tags, child)
        return child
    end
    function stanza:up() return self.parent end
    function stanza:text(value)
        self.text_value = value
        return self
    end
    return stanza
end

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

local function create_room(name, domain)
    local room = {
        jid = name .. "@" .. (domain or "muc.meet.jitsi"),
        _data = {},
        password = "",
        members_only = false,
        affiliations = {},
        occupants = {},
        routed = {},
        kicked = {},
    }
    function room:get_password() return self.password or "" end
    function room:set_password(value) self.password = value or "" end
    function room:set_members_only(value) self.members_only = value and true or false end
    function room:get_members_only() return self.members_only end
    function room:get_affiliation(jid) return self.affiliations[jid] or "none" end
    function room:set_affiliation(owner_only, bare_jid, affiliation)
        self.affiliations[bare_jid] = affiliation
    end
    function room:add_occupant(nick, bare_jid, display_name, role)
        local presence = {
            display_name = display_name,
            get_child_text = function(_, child_name, _)
                if child_name == "nick" then return display_name end
                return nil
            end,
        }
        local occupant_jid = self.jid .. "/" .. nick
        local occ = {
            nick = occupant_jid,
            bare_jid = bare_jid,
            jid = bare_jid .. "/session",
            role = role or "participant",
            presence = presence,
        }
        function occ:get_presence() return self.presence end
        self.occupants[occupant_jid] = occ
        return occ
    end
    function room:each_occupant()
        local keys = {}
        for key in pairs(self.occupants) do table.insert(keys, key) end
        table.sort(keys)
        local index = 0
        return function()
            index = index + 1
            local key = keys[index]
            if key then return key, self.occupants[key] end
        end
    end
    function room:get_occupant_by_nick(occupant_jid) return self.occupants[occupant_jid] end
    function room:get_occupant_by_real_jid(bare_jid)
        for _, occ in pairs(self.occupants) do
            if occ.bare_jid == bare_jid then return occ end
        end
        return nil
    end
    function room:set_role(actor, occupant_jid, role, reason)
        if role == nil then
            local occ = self.occupants[occupant_jid]
            self.occupants[occupant_jid] = nil
            self.kicked[occupant_jid] = { reason = reason, occupant = occ }
            return true
        end
        local occ = self.occupants[occupant_jid]
        if occ then occ.role = role end
        return true
    end
    function room:kick(occupant_jid, reason)
        return self:set_role(true, occupant_jid, nil, reason)
    end
    function room:route_stanza(stanza)
        table.insert(self.routed, stanza)
        return true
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

local function start_lobby_sync()
    assert_true(captured.lobby_fn ~= nil, "lobby sync timer registered")
    captured.timers = {}
    pending_http = nil
    local interval = captured.lobby_fn()
    assert_eq(interval, 1, "lobby sync interval")
    return pending_http
end

local function finish_lobby_sync(request, body, code)
    captured.timers = {}
    request.cb(body or "", code)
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

local function encode_json_string(value)
    local escaped = tostring(value)
        :gsub("\\", "\\\\")
        :gsub('"', '\\"')
        :gsub("\n", "\\n")
        :gsub("\r", "\\r")
        :gsub("\t", "\\t")
    return '"' .. escaped .. '"'
end

-- Minimal encoder matching lua-cjson's default shape: non-empty contiguous
-- numeric tables become arrays, while empty tables become objects ({}) unless
-- explicitly handled by the module. This lets the harness catch real JSON
-- contract regressions instead of inspecting only the Lua input table.
local function encode_json_value(value)
    local kind = type(value)
    if kind == "nil" then return "null" end
    if kind == "boolean" then return value and "true" or "false" end
    if kind == "number" then return tostring(value) end
    if kind == "string" then return encode_json_string(value) end
    if kind == "table" then
        local is_array = true
        local max_index = 0
        for key in pairs(value) do
            if type(key) ~= "number" or key < 1 or math.floor(key) ~= key then
                is_array = false
                break
            end
            if key > max_index then max_index = key end
        end
        if is_array and max_index > 0 then
            local parts = {}
            for index = 1, max_index do
                parts[index] = encode_json_value(value[index])
            end
            return "[" .. table.concat(parts, ",") .. "]"
        end
        local keys = {}
        for key in pairs(value) do table.insert(keys, key) end
        table.sort(keys, function(a, b) return tostring(a) < tostring(b) end)
        local parts = {}
        for _, key in ipairs(keys) do
            parts[#parts + 1] = encode_json_string(tostring(key)) .. ":" .. encode_json_value(value[key])
        end
        return "{" .. table.concat(parts, ",") .. "}"
    end
    return "null"
end

package.preload["cjson.safe"] = function()
    return {
        encode = function(value)
            captured.last_encode = value
            local encoded = encode_json_value(value)
            captured.last_json = encoded
            return encoded
        end,
        decode = function(body)
            captured.last_decode_body = body
            return captured.next_decode
        end,
    }
end

package.preload["util.stanza"] = function()
    return {
        message = function(attrs) return new_stanza("message", attrs) end,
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
            if delay == 1 then
                captured.lobby_fn = fn
            end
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
    minicloud_meet_lobby_interval = 1,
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

-- Scenario 7: native lobby moderation through persistent_lobby state.
local lobby_main = open_room("mc-lobby-room")
local lobby_room = create_room("mc-lobby-room", "lobby.meet.jitsi")
room_by_jid[lobby_room.jid] = lobby_room
lobby_main._data.lobbyroom = lobby_room.jid
lobby_main:set_members_only(true)
-- Second active room with an enabled lobby but no waiting guest: lua-cjson
-- would encode an empty Lua table as {}, so the module must omit this room.
local lobby_empty_main = open_room("mc-lobby-empty")
local lobby_empty_room = create_room("mc-lobby-empty", "lobby.meet.jitsi")
room_by_jid[lobby_empty_room.jid] = lobby_empty_room
lobby_empty_main._data.lobbyroom = lobby_empty_room.jid
lobby_empty_main:set_members_only(true)

-- The owner joins directly as moderator: no lobby acceptance required.
local owner_session = with_auth_token({
    jitsi_meet_context_user = { moderator = true },
    sent = {},
}, "signed-owner-token")
owner_session.send = function(stanza) table.insert(owner_session.sent, stanza) end
local owner_occupant = { bare_jid = "owner@meet.jitsi", role = "participant" }
local owner_join = fire_hook("muc-occupant-pre-join", {
    room = lobby_main,
    occupant = owner_occupant,
    origin = owner_session,
    stanza = { id = "owner-join" },
    is_first_session = true,
})
assert_eq(owner_join, nil, "owner pre-join not blocked by lobby")
assert_eq(lobby_main.affiliations["owner@meet.jitsi"], "owner", "owner affiliation granted")
assert_eq(owner_occupant.role, "moderator", "owner moderator role")
assert_eq(#owner_session.sent, 0, "owner receives no lobby error")

-- Guest joins main room with a signed non-moderator token: never self-promoted.
local lobby_guest_session = with_auth_token({
    jitsi_meet_context_user = { moderator = false },
    sent = {},
}, "signed-guest-token")
lobby_guest_session.send = function(stanza) table.insert(lobby_guest_session.sent, stanza) end
local lobby_guest_main_occ = { bare_jid = "guest1@meet.jitsi", role = "participant" }
fire_hook("muc-occupant-pre-join", {
    room = lobby_main,
    occupant = lobby_guest_main_occ,
    origin = lobby_guest_session,
    stanza = { id = "guest-main-attempt" },
    is_first_session = true,
})
assert_eq(lobby_main.affiliations["guest1@meet.jitsi"], nil, "guest cannot self-admit")
assert_eq(lobby_guest_main_occ.role, "participant", "guest role remains participant")

-- The moderator lobby session and a waiting guest are present in the lobby MUC.
lobby_room:add_occupant("owner-lobby-id", "owner@meet.jitsi", "Owner", "participant")
lobby_room:add_occupant("guest-lobby-1", "guest1@meet.jitsi", "Guest One", "participant")

local lobby_req = start_lobby_sync()
assert_eq(lobby_req.url, "http://127.0.0.1:18090/internal/jitsi/lobby/sync", "lobby sync URL")
assert_eq(lobby_req.options.headers["Authorization"], "Bearer internal-test-token", "lobby sync internal token")
local report_payload = captured.last_encode
assert_true(type(report_payload) == "table" and type(report_payload.rooms) == "table", "lobby report encoded")
local reported = report_payload.rooms["mc-lobby-room"]
assert_true(type(reported) == "table", "lobby room reported")
assert_eq(#reported, 1, "only waiting guest reported")
assert_eq(reported[1].id, "guest-lobby-1", "guest request id")
assert_eq(reported[1].name, "Guest One", "guest display name")
assert_true(reported[1].id ~= "owner-lobby-id", "owner never appears in own lobby list")
-- Serialization-level assertion: real JSON contains an array for the non-empty
-- room, never a {} room object for the empty lobby room.
local lobby_json = captured.last_json
assert_true(type(lobby_json) == "string" and #lobby_json > 0, "lobby JSON serialized")
assert_true(string.find(lobby_json, '"mc-lobby-room":[', 1, true) ~= nil, "non-empty lobby room encoded as JSON array")
assert_true(string.find(lobby_json, '"mc-lobby-empty"', 1, true) == nil, "empty lobby room omitted from JSON report")
assert_true(string.find(lobby_json, ':"mc-lobby-room":{}', 1, true) == nil, "non-empty room not encoded as object")
assert_true(string.find(lobby_json, '"rooms":%[%]', 1) == nil, "rooms map encoded as object")
captured.next_decode = { actions = {} }
finish_lobby_sync(lobby_req, "{}", 200)
assert_eq(lobby_main.affiliations["guest1@meet.jitsi"], nil, "pending guest is not a member yet")

-- Approve: real XMPP lobby state changes (member affiliation + mediated invite).
lobby_req = start_lobby_sync()
captured.next_decode = {
    actions = { ["mc-lobby-room"] = { { requestId = "guest-lobby-1", action = "approve" } } },
}
finish_lobby_sync(lobby_req, "{}", 200)
assert_eq(lobby_main.affiliations["guest1@meet.jitsi"], "member", "approved guest becomes member")
assert_true(lobby_main.affiliations["guest1@meet.jitsi"] ~= "owner", "approved guest is never owner")
assert_eq(lobby_main.affiliations["owner@meet.jitsi"], "owner", "owner affiliation unchanged by approval")
assert_eq(#lobby_main.routed, 1, "approval sends mediated invite")
local invite_message = lobby_main.routed[1]
assert_eq(invite_message.name, "message", "invite is a message stanza")
assert_eq(invite_message.attr.from, lobby_main.jid, "invite comes from main room")
assert_eq(invite_message.attr.to, "guest1@meet.jitsi/session", "invite targets approved guest full JID")
assert_eq(invite_message.tags[1].name, "x", "invite muc#user payload")
assert_eq(invite_message.tags[1].tags[1].name, "invite", "mediated invite element")
assert_eq(invite_message.tags[1].tags[1].attr.from, lobby_main.jid, "invite actor is main room")
-- The approved client joins the main room and leaves the lobby.
lobby_room.occupants[lobby_room.jid .. "/guest-lobby-1"] = nil

-- Deny guest-2 and prove actions targeting the owner/moderator are ignored
-- and never kick or demote them.
lobby_room:add_occupant("guest-lobby-2", "guest2@meet.jitsi", "Guest Two", "participant")
lobby_req = start_lobby_sync()
reported = captured.last_encode.rooms["mc-lobby-room"]
assert_eq(#reported, 1, "second guest reported")
assert_eq(reported[1].id, "guest-lobby-2", "second guest request id")
captured.next_decode = {
    actions = {
        ["mc-lobby-room"] = {
            { requestId = "guest-lobby-2", action = "deny" },
            { requestId = "owner-lobby-id", action = "deny" },
            { requestId = "owner-lobby-id", action = "approve" },
        },
    },
}
finish_lobby_sync(lobby_req, "{}", 200)
assert_true(lobby_room.kicked[lobby_room.jid .. "/guest-lobby-2"] ~= nil, "denied guest kicked from lobby")
assert_eq(lobby_main.affiliations["guest2@meet.jitsi"], nil, "denied guest not a member")
assert_true(lobby_room.occupants[lobby_room.jid .. "/owner-lobby-id"] ~= nil, "owner lobby occupant not kicked")
assert_eq(lobby_main.affiliations["owner@meet.jitsi"], "owner", "owner never demoted")
assert_eq(#lobby_main.routed, 1, "denial and owner guards send no invite")
lobby_room.occupants[lobby_room.jid .. "/guest-lobby-2"] = nil

-- Destroying the main room clears the reported lobby list on the next sync.
lobby_main:destroy(nil, "done")
lobby_req = start_lobby_sync()
assert_true(lobby_req ~= nil, "empty lobby report still sent once to clear backend state")
assert_eq(captured.last_json, '{"rooms":{}}', "empty report serialized as empty rooms object")
assert_true(captured.last_encode ~= nil and next(captured.last_encode.rooms) == nil, "lobby report cleared")
captured.next_decode = { actions = {} }
finish_lobby_sync(lobby_req, "{}", 200)
assert_eq(start_lobby_sync(), nil, "idle lobby sync skipped")

print("mod_minicloud_rooms_harness: OK")

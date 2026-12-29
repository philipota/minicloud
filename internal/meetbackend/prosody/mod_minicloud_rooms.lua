-- mod_minicloud_rooms.lua
--
-- Pod-local Prosody policy module for MiniCloud Meet.
--
-- The reservations API (mod_reservations) creates rooms only after asking the
-- Meet backend for their policy (lobby, password, participant quota, expiry).
-- This module complements it with:
--   * JWT moderator -> MUC owner affiliation (guest tokens never self-promote),
--   * periodic active-room checks against the Meet backend so revoked or
--     expired rooms are destroyed immediately and cannot be re-joined,
--   * live password/quota/lobby updates for already-active rooms.
--
-- Container-local requests use MINICLOUD_MEET_INTERNAL_TOKEN and never leave
-- the pod loopback.

local http = require "net.http";
local json = require "cjson.safe";
local st = require "util.stanza";
local jid = require "util.jid";
local timer = require "util.timer";
local util = module:require "util";
local process_host_module = util.process_host_module;
local is_healthcheck_room = util.is_healthcheck_room;
local is_admin = util.is_admin;
local get_room_from_jid = util.get_room_from_jid;

local main_muc = module:get_option_string("main_muc");
if not main_muc then
    module:log("error", "minicloud_rooms: main_muc option missing, disabling module");
    return;
end

local backend_url = module:get_option_string("minicloud_meet_internal_url",
    os.getenv("MINICLOUD_MEET_INTERNAL_URL") or "http://127.0.0.1:18090/internal/jitsi");
local internal_token = module:get_option_string("minicloud_meet_internal_token",
    os.getenv("MINICLOUD_MEET_INTERNAL_TOKEN") or "");
local check_interval = tonumber(module:get_option("minicloud_meet_check_interval", 2)) or 2;
if check_interval < 1 then check_interval = 1 end

if internal_token == "" then
    module:log("warn", "minicloud_rooms: no internal token configured; revocation checks will fail");
end

local active_rooms = {};
local blocked_rooms = {};
local checking = false;

local function request_headers()
    return {
        ["Authorization"] = "Bearer " .. internal_token;
        ["Accept"] = "application/json";
        ["Content-Type"] = "application/json";
        ["User-Agent"] = "MiniCloud-Meet-Prosody";
    };
end

local function apply_policy(room, policy)
    if not room or type(policy) ~= "table" then return end
    local maxp = tonumber(policy.maxParticipants);
    if maxp and maxp >= 1 and room._data.max_occupants ~= maxp then
        room._data.max_occupants = maxp;
        module:log("info", "minicloud_rooms: max participants updated to %d for %s", maxp, room.jid);
    end
    if policy.password ~= nil then
        local wanted = tostring(policy.password);
        local current = room:get_password() or "";
        if current ~= wanted then
            local ok, err = pcall(function()
                if wanted == "" then
                    room:set_password(nil);
                else
                    room:set_password(wanted);
                end
            end);
            if ok then
                module:log("info", "minicloud_rooms: password policy updated for %s", room.jid);
            else
                module:log("warn", "minicloud_rooms: password update failed for %s: %s", room.jid, tostring(err));
            end
        end
    end
    if policy.lobby ~= nil then
        local want_lobby = policy.lobby == true or policy.lobby == "true";
        local lobby_enabled = room:get_members_only() and room._data.lobbyroom ~= nil;
        if want_lobby and not lobby_enabled then
            prosody.events.fire_event("create-persistent-lobby-room", {
                room = room;
                reason = "minicloud-policy";
                skip_display_name_check = true;
            });
        elseif not want_lobby and room._data.lobbyroom then
            prosody.events.fire_event("destroy-lobby-room", {
                room = room;
                message = "Lobby disabled by room policy";
            });
            pcall(function() room:set_members_only(false); end);
        end
    end
end

local function destroy_room_by_name(name, reason)
    blocked_rooms[name] = true;
    local room_jid = active_rooms[name];
    active_rooms[name] = nil;
    if not room_jid then return end
    local room = get_room_from_jid(room_jid);
    if room then
        module:log("info", "minicloud_rooms: destroying %s (%s)", room_jid, reason);
        room:destroy(nil, reason);
    end
end

local function check_rooms_once()
    if checking then return check_interval end
    local names = {};
    for name in pairs(active_rooms) do
        table.insert(names, name);
    end
    if #names == 0 then return check_interval end
    table.sort(names);
    local body = json.encode({ rooms = names });
    if not body then return check_interval end
    checking = true;

    local function callback(response_body, response_code)
        checking = false;
        if response_code ~= 200 then
            module:log("warn", "minicloud_rooms: backend check failed with HTTP %s", tostring(response_code));
            return;
        end
        local data = json.decode(response_body);
        if type(data) ~= "table" then
            module:log("warn", "minicloud_rooms: invalid backend check payload");
            return;
        end
        for _, field in ipairs({ "revoked", "expired", "missing" }) do
            local list = data[field];
            if type(list) == "table" then
                for _, name in ipairs(list) do
                    destroy_room_by_name(tostring(name), "Meeting expired or revoked");
                end
            end
        end
        if type(data.policies) == "table" then
            for name, policy in pairs(data.policies) do
                local room_jid = active_rooms[name];
                if room_jid then
                    local room = get_room_from_jid(room_jid);
                    if room then
                        apply_policy(room, policy);
                    end
                end
            end
        end
    end

    local ok, err = pcall(http.request, backend_url .. "/rooms/check", {
        method = "POST";
        headers = request_headers();
        body = body;
    }, callback);
    if not ok then
        checking = false;
        module:log("warn", "minicloud_rooms: could not contact backend: %s", tostring(err));
    else
        timer.add_task(check_interval + 8, function()
            checking = false;
        end);
    end
    return check_interval;
end

timer.add_task(check_interval, check_rooms_once);

process_host_module(main_muc, function(host_module, host)
    host_module:hook("muc-room-created", function(event)
        local room = event.room;
        if not room or is_healthcheck_room(room.jid) then return end
        local name = jid.node(room.jid);
        if name then
            active_rooms[name] = room.jid;
        end
    end);

    host_module:hook("muc-room-destroyed", function(event)
        local room = event.room;
        if not room then return end
        local name = jid.node(room.jid);
        if name then
            active_rooms[name] = nil;
        end
    end, -1);

    host_module:hook("muc-occupant-pre-join", function(event)
        local room, occupant, session, stanza = event.room, event.occupant, event.origin, event.stanza;
        if not room or is_healthcheck_room(room.jid) then return end
        local name = jid.node(room.jid);
        if name and blocked_rooms[name] then
            session.send(st.error_reply(stanza, "cancel", "not-allowed", "Meeting expired or revoked"));
            return true;
        end
        if event.is_first_session == false then return end
        if not session or not session.auth_token or is_admin(occupant.bare_jid) then return end
        local user = session.jitsi_meet_context_user;
        if type(user) ~= "table" then return end
        local moderator = user.moderator == true or user.moderator == "true"
            or user.affiliation == "owner" or user.affiliation == "moderator";
        if moderator then
            room:set_affiliation(true, occupant.bare_jid, "owner");
            occupant.role = "moderator";
            module:log("debug", "minicloud_rooms: granted moderator to %s in %s", occupant.bare_jid, room.jid);
        end
    end, 5);
end);

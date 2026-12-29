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

-- With ENABLE_GUESTS=1, Jitsi loads XMPP_MODULES on both the main and guest
-- VirtualHosts. Register the timer and MUC hooks only once.
if prosody and prosody._minicloud_rooms_loaded then
    return;
end
if prosody then
    prosody._minicloud_rooms_loaded = true;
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
local room_expiry = {};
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

-- Converts a proleptic Gregorian date to days since 1970-01-01 in UTC,
-- independently of the container timezone / Lua os.date implementation.
local function days_from_civil(year, month, day)
    if month <= 2 then
        year = year - 1;
    end
    local era = math.floor(year / 400);
    local yoe = year - era * 400;
    local mp = (month + 9) % 12;
    local doy = math.floor((153 * mp + 2) / 5) + day - 1;
    local doe = yoe * 365 + math.floor(yoe / 4) - math.floor(yoe / 100) + doy;
    return era * 146097 + doe - 719468;
end

local function parse_rfc3339(value)
    if type(value) ~= "string" then return nil end
    local year, month, day, hour, minute, second, rest =
        value:match("^(%d%d%d%d)%-(%d%d)%-(%d%d)[Tt ](%d%d):(%d%d):(%d%d)(.*)$");
    if not year then return nil end
    local fraction = rest:match("^(%.%d+)");
    if fraction then
        rest = rest:sub(#fraction + 1);
    end
    local offset = 0;
    if rest == "" or rest == "Z" or rest == "z" then
        offset = 0;
    else
        local sign, off_hour, off_minute = rest:match("^([+-])(%d%d):?(%d%d)$");
        if not sign then return nil end
        offset = (tonumber(off_hour) * 60 + tonumber(off_minute)) * 60;
        if sign == "-" then
            offset = -offset;
        end
    end
    local seconds = days_from_civil(tonumber(year), tonumber(month), tonumber(day)) * 86400
        + tonumber(hour) * 3600 + tonumber(minute) * 60 + tonumber(second) - offset;
    return seconds;
end

local function policy_expiry_epoch(policy)
    local epoch = tonumber(policy.expiresAtEpoch);
    if epoch then return epoch end
    return parse_rfc3339(policy.expiresAt);
end

local function destroy_room_by_name(name, reason)
    blocked_rooms[name] = true;
    room_expiry[name] = nil;
    local room_jid = active_rooms[name];
    active_rooms[name] = nil;
    if not room_jid then return end
    local room = get_room_from_jid(room_jid);
    if room then
        module:log("info", "minicloud_rooms: destroying %s (%s)", room_jid, reason);
        room:destroy(nil, reason);
    end
end

local function enforce_local_expiry()
    local now = os.time();
    local expired = {};
    for name, expiry in pairs(room_expiry) do
        if active_rooms[name] and now >= expiry then
            table.insert(expired, name);
        end
    end
    table.sort(expired);
    for _, name in ipairs(expired) do
        destroy_room_by_name(name, "Meeting expired");
    end
end

local function apply_policy(room, policy)
    if not room or type(policy) ~= "table" then return false end
    local name = jid.node(room.jid);
    local expiry = policy_expiry_epoch(policy);
    if expiry then
        if os.time() >= expiry then
            if name then
                destroy_room_by_name(name, "Meeting expired");
            else
                pcall(function() room:destroy(nil, "Meeting expired"); end);
            end
            return false;
        end
        if name then
            room_expiry[name] = expiry;
        end
    end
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
    return true;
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
            enforce_local_expiry();
            return;
        end
        local data = json.decode(response_body);
        if type(data) ~= "table" then
            module:log("warn", "minicloud_rooms: invalid backend check payload");
            enforce_local_expiry();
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
        enforce_local_expiry();
    end

    local ok, err = pcall(http.request, backend_url .. "/rooms/check", {
        method = "POST";
        headers = request_headers();
        body = body;
    }, callback);
    if not ok then
        checking = false;
        module:log("warn", "minicloud_rooms: could not contact backend: %s", tostring(err));
        enforce_local_expiry();
    else
        timer.add_task(check_interval + 8, function()
            checking = false;
            enforce_local_expiry();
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
            if blocked_rooms[name] then
                module:log("info", "minicloud_rooms: refusing creation of blocked room %s", room.jid);
                pcall(function() room:destroy(nil, "Meeting expired or revoked"); end);
                return;
            end
            active_rooms[name] = room.jid;
            room_expiry[name] = nil;
        end
    end);

    host_module:hook("muc-room-destroyed", function(event)
        local room = event.room;
        if not room then return end
        local name = jid.node(room.jid);
        if name then
            active_rooms[name] = nil;
            room_expiry[name] = nil;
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

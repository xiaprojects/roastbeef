"""Drive the settings addon: every tab, every save, and what it posts.

The settings screen is the one place in the HMI that writes configuration, so
this file tests the writes rather than the pixels. Three contracts matter:

  1. **What is posted is what the daemon accepts.** `/setSettings` type-asserts
     every key it knows (`handleSettingsSetRequest` in managementinterface.go):
     `val.(bool)`, `int(val.(float64))`, `val.(string)`. A value of the wrong
     type does not fail the request, it *panics the handler*, so every body this
     form posts is checked against CONF_TYPES below - a table written here, from
     the daemon, independently of the JavaScript being tested.
  2. **Only what changed is posted.** Editing the G meter limits must not re-post
     `IMUMapping`: the daemon drops the orientation quaternions and re-levels the
     AHRS whenever that key arrives, which would cage the attitude mid-flight.
  3. **A save round-trips.** After Save the value is in the daemon and comes back
     on Reload, and the plates that already read the file (the EMS gauges, the
     knob's navigation list) are refreshed without a page reload.

The form is also expected to refuse to post what the daemon would mangle:
out-of-range numbers (an input that fails its own min/max leaves the Angular
model undefined, which would otherwise be posted as 0) and malformed identifier
lists are blocked at the Save button with a message.

Addons are not in the captured `/addons` fixture, so the addon is registered on
the fake backend before the browser starts (see the ADDON constant).
"""

import json
import sys

from plates import Display, Result

ADDON = {"name": "settings", "js": "addons/js/settings.js", "hash": "/addons/settings",
         "html": "addons/settings.html", "controller": "SettingsCtrl"}
# Settings > AHRS links to it only on a unit that has it
MAG_ADDON = {"name": "magnetometer", "js": "addons/js/magnetometer.js", "hash": "/addons/magnetometer",
             "html": "addons/magnetometer.html", "controller": "MagnetometerCtrl"}

# Every stratux.conf key this screen may post, and the JSON type the daemon
# asserts for it. Derived from managementinterface.go, NOT from the addon.
CONF_TYPES = {
    "Autopilot_HomeWaypoint": dict,
    "MagAxisMappingX": list, "MagAxisMappingY": list, "MagAxisMappingZ": list,
    "IMUMapping": list, "GLimits": str, "AltitudeOffset": int,
    "AttitudeSourcePriority": list, "AttitudeSerialInDevice": str, "AttitudeSerialInBaud": int,
    "RemoteSensorDevices": list, "ControlSerialDevices": list, "GPS_Backup_RBSerial": bool, "GPS_Backup_StartDelaySec": int,
    "Quorum_PitchDeg": float, "Quorum_RollDeg": float, "Quorum_HeadingDeg": float, "Quorum_AltitudeFt": float,
    "Quorum_AirspeedKt": float, "Quorum_AirspeedMinKt": float, "Quorum_SetSec": float, "Quorum_ClearSec": float,
    "Quorum_Offsets": list,
    "OwnshipModeS": str, "WatchList": str, "PPM": int, "Dump1090Gain": float,
    "EstimateBearinglessDist": bool, "DisplayTrafficSource": bool, "SerialOutput": dict,
    "GPS_Enabled": bool, "UAT_Enabled": bool, "ES_Enabled": bool, "OGN_Enabled": bool,
    "AIS_Enabled": bool, "APRS_Enabled": bool, "IMU_Sensor_Enabled": bool,
    "BMP_Sensor_Enabled": bool, "MS4525DO_Enabled": bool, "AirspeedScale": float, "PWMDutyMin": int, "Ping_Enabled": bool, "Pong_Enabled": bool,
    "OGNI2CTXEnabled": bool, "Camera_Enabled": bool, "Audio_Enabled": bool, "Alerts_Tts": bool, "CloudUpload_Auto": bool,
    "Autopilot_Enabled": bool, "AutopilotUdp_Enabled": bool, "AutopilotUdp_Port": int,
    "Keypad_Enabled": bool, "Radio_Enabled": bool, "EMS_Enabled": bool, "SwitchBoard_Enabled": bool,
    "Terrain_Enabled": bool, "Terrain_Alerts_Enabled": bool, "Terrain_Alerts_MinSpeedKmh": int,
    "Switches": list,
}

# What /setSettings reads out of each entry of "Switches", with the type it
# asserts (Name/Uri .(string), Type .(float64)); anything else is dropped.
SWITCH_FIELDS = {"Name": str, "Type": int, "Uri": str}

# The display's own audio flags, in localStorage (Display_Audio_*), as the
# services and the Switchboard's display toggles read them.
AUDIO_FLAGS = ["Display_Audio_Enabled", "Display_Audio_GLoad_Enabled", "Display_Audio_Alerts_Enabled",
               "Display_Audio_Alerts_WithTts_Enabled", "Display_Audio_UnusualAttitude_Enabled", "Display_Audio_Agl_Enabled",
               "Display_Audio_AircraftLimits_Enabled"]
# The spoken callout flags are on until turned off: a key never written reads as on.
AUDIO_DEFAULT_ON = {"Display_Audio_UnusualAttitude_Enabled", "Display_Audio_Agl_Enabled",
                    "Display_Audio_AircraftLimits_Enabled"}


def audio_flag_on(key, stored):
    return stored != "false" if key in AUDIO_DEFAULT_ON else stored == "true"

SECTIONS = ["aircraft", "ems", "autopilot", "ahrs", "receiver", "hardware", "switchboard", "audio",
            "display", "navigation", "keypad"]

# The addon lives in the routed view; the sidebar carries its own EMS gauges and
# panels, so every selector is anchored to [ui-view] to keep them apart.
VIEW = "[ui-view] "
SCOPE = "angular.element(document.querySelector('[ui-view] .addonSettings')).scope()"
MAIN = "angular.element(document.body).scope()"
SAVE = VIEW + ".addonSettings .btn-primary.btn-block"


# -- driving the form ------------------------------------------------------

def tab(d, label):
    d.page.eval("Array.from(document.querySelectorAll(%s)).find(b => b.textContent.trim().startsWith(%s)).click()"
                % (json.dumps(VIEW + ".addonSettingsTabs button"), json.dumps(label)))
    d.page.pump(0.5)


def set_input(d, model, value):
    d.page.eval("(function(){var i=document.querySelector(%s); i.value=%s;"
                " i.dispatchEvent(new Event('input',{bubbles:true}));})()"
                % (json.dumps(VIEW + "[ng-model='%s']" % model), json.dumps(str(value))))
    d.page.pump(0.3)


def set_input_nth(d, model, value, nth=0):
    d.page.eval("(function(){var i=document.querySelectorAll(%s)[%d]; i.value=%s;"
                " i.dispatchEvent(new Event('input',{bubbles:true}));})()"
                % (json.dumps(VIEW + "[ng-model='%s']" % model), nth, json.dumps(str(value))))
    d.page.pump(0.3)


def select_text(d, model, text, nth=0):
    d.page.eval("(function(){var s=document.querySelectorAll(%s)[%d];"
                " s.value=Array.from(s.options).find(o=>o.textContent.trim()==%s).value;"
                " s.dispatchEvent(new Event('change',{bubbles:true}));})()"
                % (json.dumps(VIEW + "select[ng-model='%s']" % model), nth, json.dumps(text)))
    d.page.pump(0.3)


def toggle(d, model):
    d.page.eval("(function(){var e=document.querySelector(%s); (e.querySelector('.switch')||e).click();})()"
                % json.dumps(VIEW + "ui-switch[ng-model='%s']" % model))
    d.page.pump(0.3)


def press(d, text):
    """Press the button whose label contains `text`."""
    return d.page.eval("(function(){var b=Array.from(document.querySelectorAll(%s))"
                       ".find(b=>b.textContent.includes(%s)); if(!b) return false; b.click(); return true;})()"
                       % (json.dumps(VIEW + ".addonSettings button, " + VIEW + ".addonSettings a.btn"),
                          json.dumps(text))) and d.page.pump(0.4) is None


def click_icon(d, icon, panel=None):
    """Click an icon button (fa-plus, fa-arrow-up, ...), optionally the one in
    the panel whose heading starts with `panel`."""
    hit = d.page.eval("(function(){var root=%s; if(!root) return false;"
                      " var i=root.querySelector(%s); if(!i) return false;"
                      " i.parentElement.click(); return true;})()"
                      % ("Array.from(document.querySelectorAll(%s)).map(h=>h.parentElement)"
                         ".find(p=>p.querySelector('.panel-heading').textContent.trim().startsWith(%s))"
                         % (json.dumps(VIEW + ".addonSettings .panel-heading"), json.dumps(panel))
                         if panel else "document.querySelector(%s)" % json.dumps(VIEW + ".addonSettings"),
                         json.dumps("." + icon)))
    if not hit:
        raise AssertionError("no %s icon%s" % (icon, (" in " + panel) if panel else ""))
    d.page.pump(0.4)


def unit_options(d):
    """The texts the gauge editor's Unit picker offers."""
    return d.page.eval("Array.from(document.querySelector(%s).options).map(o=>o.textContent.trim()).filter(t=>t)"
                       % json.dumps(VIEW + "select[ng-model='gauge.unit']"))


def badge(d):
    return d.page.eval("(document.querySelector(%s)||{}).textContent"
                       % json.dumps(VIEW + ".addonSettings .panel-heading .label.pull-right")) or ""


def blocked(d):
    """(Save disabled?, the reason shown to the pilot)"""
    return (d.page.eval("document.querySelector(%s).disabled" % json.dumps(SAVE)),
            d.page.eval("(document.querySelector(%s)||{}).textContent"
                        % json.dumps(VIEW + ".addonSettings .text-warning")) or "")


def save(d):
    d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})" % json.dumps(SAVE))
    d.page.pump(0.3)
    d.page.click(SAVE)
    d.page.pump(1.2)


def posts(d, path="/setSettings", since=0):
    """The JSON bodies posted to `path`, from index `since` on."""
    out = []
    for p, b in d.srv.posted:
        if p.split("?")[0] == path:
            try:
                out.append(json.loads(b))
            except ValueError:
                out.append(b)
    return out[since:]


def count(d, path="/setSettings"):
    return len(posts(d, path))


# -- the sections ----------------------------------------------------------

def load_test(d, res):
    res.check(d.page.eval("typeof " + SCOPE + " === 'object'"), "addon plate renders")
    labels = d.page.eval("Array.from(document.querySelectorAll(%s)).map(b=>b.textContent.trim()).join('|')"
                         % json.dumps(VIEW + ".addonSettingsTabs button"))
    res.check(all(s.lower() in labels.lower() for s in ("Aircraft", "EMS", "Autopilot", "AHRS",
                                                        "Receiver", "Hardware", "Switchboard", "Audio",
                                                        "Display", "Navigation", "Keypad", "Cloud", "Storage")),
              "every section has a tab", labels)
    loaded = [s for s in SECTIONS if d.page.eval(SCOPE + ".%s !== null" % s)]
    res.check(len(loaded) == len(SECTIONS), "every section loads its configuration",
              "%d/%d: %s" % (len(loaded), len(SECTIONS), ",".join(s for s in SECTIONS if s not in loaded)))
    res.check(not d.js_errors(), "no JS errors while loading", d.js_errors()[:1])
    res.check(not [m for m in d.srv.missing if "settings" in m], "no missing assets",
              [m for m in d.srv.missing if "settings" in m][:2])


def aircraft_test(d, res):
    """aircraft.json: the profile every other plate reads on entry."""
    tab(d, "Aircraft")
    set_input(d, "aircraft.name", "I-TEST")
    select_text(d, "aircraft.units.speed", "KT")
    res.check(d.page.eval(SCOPE + ".aircraft.units.speedConversionFromKmh.multiply") == 0.539957,
              "picking a unit fills in its conversion factor")
    res.check(unit_options(d) == ["KMH", "KT", "MPH"],
              "the speed gauge's Unit offers the speed units", unit_options(d))
    res.check(badge(d) == "MODIFIED", "an edit is flagged as unsaved", badge(d))
    res.check(d.page.eval("document.querySelectorAll(%s).length > 0"
                          % json.dumps(VIEW + ".addonSettingsTabs .label-warning")),
              "the tab of an edited section is marked")

    before = count(d, "/settings/aircraft.json")
    save(d)
    body = posts(d, "/settings/aircraft.json", before)[-1]
    res.check(badge(d) == "SAVED", "saving reports success", badge(d))
    res.check(body.get("name") == "I-TEST" and body["units"]["speed"] == "KT",
              "the edited values are written to aircraft.json")
    res.check("$$hashKey" not in json.dumps(body), "Angular's $$hashKey never reaches the file")
    res.check(all(k in body["GPSGroundSpeed"] for k in ("raw", "speed", "speedDegree", "speedTicks")),
              "the gauge's runtime fields survive a save")
    res.check(d.page.eval("window.aircraftData.name") == "I-TEST",
              "the profile the other plates read is refreshed at once")

    press(d, "Reload")
    d.page.pump(1.0)
    res.check(d.page.eval(SCOPE + ".aircraft.name") == "I-TEST",
              "the value comes back from the daemon on reload",
              d.page.eval(SCOPE + ".aircraft.name"))
    d.shot("settings_aircraft")


def ems_test(d, res):
    """ems.json: the engine gauges drawn by the EMS plate and the sidebar."""
    tab(d, "EMS")
    n = d.page.eval(SCOPE + ".ems.widgets.length")
    res.check(n > 0, "the gauges are listed", "%d gauges" % n)
    d.page.eval("document.querySelectorAll(%s)[3].click()" % json.dumps(VIEW + ".addonSettingsWidgets tr"))
    d.page.pump(0.3)
    res.check(d.page.eval("document.querySelectorAll(%s).length"
                          % json.dumps(VIEW + ".addonSettingsWidgets tr.addonSettingsSelected")) == 1,
              "tapping a gauge selects it for editing")
    set_input(d, "gauge.label", "ENGINE RPM")
    click_icon(d, "fa-arrow-up")
    res.check(d.page.eval(SCOPE + ".ems.widgets[1].label") == "ENGINE RPM",
              "a gauge can be moved up the list", d.page.eval(SCOPE + ".ems.widgets.slice(0,3).map(w=>w.label).join(',')"))
    click_icon(d, "fa-plus", panel="Gauges")
    res.check(d.page.eval(SCOPE + ".ems.widgets.length") == n + 1, "a gauge can be added")

    # The Unit is picked from what its source can carry, not typed.
    res.check(unit_options(d) == ["RPM", "100rpm"] and d.page.eval(SCOPE + ".gauge.unit") == "RPM",
              "a new gauge offers its source's units and takes the first", unit_options(d))
    select_text(d, "gauge.source", "oilpressure")
    res.check(unit_options(d) == ["PSI", "bar", "kPa"] and d.page.eval(SCOPE + ".gauge.unit") == "PSI",
              "a new source swaps in its own units", unit_options(d))
    select_text(d, "gauge.unit", "bar")
    select_text(d, "gauge.source", "fuelpressure")
    res.check(d.page.eval(SCOPE + ".gauge.unit") == "bar",
              "a unit that still fits the new source is kept", d.page.eval(SCOPE + ".gauge.unit"))
    select_text(d, "gauge.source", "cht1")
    res.check(unit_options(d) == ["°C"] and d.page.eval(SCOPE + ".gauge.unit") == "°C",
              "a temperature is stored in °C", unit_options(d))

    before = count(d, "/settings/ems.json")
    save(d)
    body = posts(d, "/settings/ems.json", before)[-1]
    res.check(len(body["widgets"]) == n + 1, "every gauge is written to ems.json")
    res.check(body["widgets"][-1]["source"] == "cht1" and body["widgets"][-1]["unit"] == "°C",
              "the picked source and unit are written", body["widgets"][-1].get("unit"))
    res.check("activeColor" not in json.dumps(body),
              "the arcs' runtime colour never reaches the file")
    res.check(d.page.eval(MAIN + ".EMS.length") == n + 1 and
              d.page.eval(MAIN + ".EMS[1].label") == "ENGINE RPM",
              "the EMS plate and sidebar pick up the new gauges")
    res.check(d.page.eval(MAIN + ".EMS[0].speedTicks.length") > 0,
              "the refreshed gauges keep their scale ticks")
    d.shot("settings_ems")


# Covers: RB-HLR-DSP-180
def check_navigation_empty(d, res):
    """An empty navigation.json (#241) opens with the built-in lists, and Save writes them."""
    d.srv.rest["/settings/navigation.json"] = b""
    try:
        tab(d, "Navigation")
        d.page.eval(SCOPE + ".reload('navigation')")
        d.page.pump(0.8)
        why = d.page.eval(SCOPE + ".state.navigation.saveError") or ""
        res.check("Save writes it" in why, "an empty navigation.json says so", why)
        before = count(d, "/settings/navigation.json")
        save(d)
        body = posts(d, "/settings/navigation.json", before)[-1]
        res.check(sorted(body) == ["navigationSort", "navigationSortLandscape", "navigationSortPortrait", "navigationSortSquare"]
                  and all(len(v) > 10 for v in body.values()), "Save writes a list for every shape", {k: len(v) for k, v in body.items()})
    finally:
        del d.srv.rest["/settings/navigation.json"]
        d.page.eval(SCOPE + ".reload('navigation')")
        d.page.pump(0.8)


def navigation_test(d, res):
    """navigation.json: the plate order the knob rotates through."""
    tab(d, "Navigation")
    shape = d.page.eval(SCOPE + ".displayShape")
    res.check(d.page.eval(SCOPE + ".edit.navigationList") == "navigationSort" + shape,
              "the list this display actually uses is the one opened", shape)
    entries = d.page.eval(SCOPE + ".navigationEntries().length")
    d.page.eval("document.querySelectorAll(%s)[2].querySelector('.fa-arrow-down').parentElement.click()"
                % json.dumps(VIEW + ".addonSettingsList tr"))
    d.page.pump(0.4)
    select_text(d, "edit.navigationAdd", "ota")
    press(d, "Append to list")
    res.check(d.page.eval(SCOPE + ".navigationEntries().length") == entries + 1,
              "a plate can be appended to the list")

    before = count(d, "/settings/navigation.json")
    save(d)
    body = posts(d, "/settings/navigation.json", before)[-1]
    res.check(body["navigationSort" + shape][-1] == "#/ota",
              "the new order is written to navigation.json")
    res.check(len(body["navigationSort"]) > 0 and "navigationSortSquare" in body,
              "the lists of the other display shapes are kept")
    res.check(d.page.eval(MAIN + ".keypadSettingsNavigation.slice(-1)[0]") == "#/ota",
              "the knob follows the new order without a reload")
    d.shot("settings_navigation")


def keypad_test(d, res):
    """keypad.json: key names to knob functions, and direct keys to plates."""
    tab(d, "Keypad")
    set_input(d, "keypadText[fn.key]", "1, MediaTrackNext, F5,")
    res.check(d.page.eval("JSON.stringify(" + SCOPE + ".keypad.keypad.KEYPAD_MAPPING_PREV)") ==
              '["1","MediaTrackNext","F5"]',
              "a comma separated list becomes an array, blanks dropped",
              d.page.eval("JSON.stringify(" + SCOPE + ".keypad.keypad.KEYPAD_MAPPING_PREV)"))
    select_text(d, "edit.directKeyMap", "Portrait")
    set_input(d, "edit.directKeyAdd.key", "Z")
    select_text(d, "edit.directKeyAdd.href", "radar")
    press(d, "Add / replace key")
    res.check(d.page.eval("(" + SCOPE + ".keypad.keypad.directKeyPortrait.Z||{}).href") == "#/radar",
              "a direct key can be added to a display-shape map")

    before = count(d, "/settings/keypad.json")
    save(d)
    body = posts(d, "/settings/keypad.json", before)[-1]
    res.check(body["keypad"]["directKeyPortrait"]["Z"]["href"] == "#/radar",
              "the direct key is written to keypad.json")
    res.check("cacheFunctions" not in json.dumps(body),
              "the knob service's runtime cache never reaches the file")
    res.check(d.page.eval("JSON.stringify(" + MAIN + ".keypadSettings.KEYPAD_MAPPING_PREV)") ==
              '["1","MediaTrackNext","F5"]',
              "the knob picks up the new mapping without a reload")
    res.check(d.page.eval("!(" + MAIN + ".keypadSettings.hasOwnProperty('cacheFunctions'))"),
              "the knob's key cache is dropped so it is rebuilt")
    d.shot("settings_keypad")


def autopilot_test(d, res):
    """Autopilot_HomeWaypoint: the Bring Me Home target, in stratux.conf."""
    tab(d, "Autopilot")
    set_input(d, "autopilot.Autopilot_HomeWaypoint.Lat", "")
    disabled, why = blocked(d)
    res.check(disabled and "atitude" in why, "an empty latitude blocks Save", why)
    press(d, "Use current GPS position")
    res.check(d.page.eval(SCOPE + ".autopilot.Autopilot_HomeWaypoint.Lat") ==
              d.page.eval("Number(window.situation.GPSLatitude.toFixed(6))"),
              "the current position can be taken as home")
    set_input(d, "autopilot.Autopilot_HomeWaypoint.Cmt", "Hangar")

    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    home = body["Autopilot_HomeWaypoint"]
    res.check(sorted(home.keys()) == ["Cmt", "Ele", "Lat", "Lon"],
              "the waypoint is posted with the four fields the daemon reads", sorted(home.keys()))
    res.check(isinstance(home["Ele"], int) and not isinstance(home["Ele"], bool),
              "the elevation is posted as a whole number", repr(home["Ele"]))
    d.shot("settings_autopilot")


def ahrs_test(d, res):
    """IMUMapping, GLimits, AltitudeOffset - the sensor installation."""
    tab(d, "AHRS")
    res.check(d.page.eval("!!document.querySelector(%s)" % json.dumps(VIEW + "[ng-model='ahrs.AltitudeOffset']"))
              == bool(d.page.eval(SCOPE + ".conf.BMP_Sensor_Enabled")),
              "the altitude offset is offered only with a baro sensor")
    set_input(d, "ahrs.GLimits", "-1.76 x")
    disabled, why = blocked(d)
    res.check(disabled and "G limits" in why, "malformed G limits block Save", why)
    set_input(d, "ahrs.GLimits", "-1.76 4.4")
    set_input(d, "ahrs.AltitudeOffset", "-25")

    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body.get("GLimits") == "-1.76 4.4" and body.get("AltitudeOffset") == -25,
              "the limits and the offset are posted", json.dumps(body))
    # The daemon drops the orientation quaternions and re-levels whenever
    # IMUMapping arrives, so it must not ride along with an unrelated edit.
    res.check("IMUMapping" not in body,
              "an unrelated edit does not re-post IMUMapping (no surprise re-level)")

    select_text(d, "ahrs.IMUMapping[0]", "+Y toward nose (RY836AI)")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body.get("IMUMapping") == [2, 0], "changing the forward axis posts it", json.dumps(body))

    # The attitude source priority: six slots, posted as the list without the empty ones.
    res.check(d.page.eval(SCOPE + ".ahrs.AttitudeSourcePriority.join()") == "INTERNAL,,,,,",
              "the default priority is the internal IMU alone")
    select_text(d, "ahrs.AttitudeSourcePriority[slot]", "Internal IMU", nth=1)
    disabled, why = blocked(d)
    res.check(disabled and "once" in why, "a source listed twice blocks Save", why)
    select_text(d, "ahrs.AttitudeSourcePriority[slot]", "RB-02 serial", nth=1)
    disabled, why = blocked(d)
    res.check(disabled and "device" in why, "RB-02 serial without a device blocks Save", why)
    set_input(d, "ahrs.AttitudeSerialInDevice", "/dev/ttyACM2")
    select_text(d, "ahrs.AttitudeSourcePriority[slot]", "Network (EFIS)", nth=2)
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body.get("AttitudeSourcePriority") == ["INTERNAL", "RB-SERIAL", "NETWORK"]
              and body.get("AttitudeSerialInDevice") == "/dev/ttyACM2" and "IMUMapping" not in body,
              "the priority list and the device are posted", json.dumps(body))

    # A remote sensor device (main/remotesensor.go): a row per device, offered in the slots
    # as "Device <path>", posted as {Device, Baud}; a relative path blocks Save. The
    # comparison thresholds are posted as numbers.
    d.page.eval(SCOPE + ".addRemoteSensor(); " + SCOPE + ".$apply()")
    d.page.pump(0.3)
    set_input_nth(d, "d.Device", "ttyACM3")
    disabled, why = blocked(d)
    res.check(disabled and "device path" in why, "a relative remote device path blocks Save", why)
    set_input_nth(d, "d.Device", "/dev/ttyACM3")
    set_input_nth(d, "d.Baud", "57600")
    d.page.eval(SCOPE + ".$apply()")
    d.page.pump(0.3)
    select_text(d, "ahrs.AttitudeSourcePriority[slot]", "Device /dev/ttyACM3", nth=3)
    set_input(d, "ahrs.Quorum_HeadingDeg", "8")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body.get("RemoteSensorDevices") == [{"Device": "/dev/ttyACM3", "Baud": 57600}]
              and body.get("AttitudeSourcePriority") == ["INTERNAL", "RB-SERIAL", "NETWORK", "SERIAL:/dev/ttyACM3"]
              and body.get("Quorum_HeadingDeg") == 8,
              "a remote device, its slot and a threshold are posted", json.dumps(body))

    # The GNSS backup (main/gpsbackup.go): off, and its wait hidden, until switched on.
    wait_input = "!!document.querySelector('[ui-view] [ng-model=\"ahrs.GPS_Backup_StartDelaySec\"]')"
    res.check(d.page.eval(SCOPE + ".ahrs.GPS_Backup_RBSerial") is False and not d.page.eval(wait_input),
              "the GNSS backup is off by default")
    d.page.eval(SCOPE + ".ahrs.GPS_Backup_RBSerial = true; " + SCOPE + ".$apply()")
    d.page.pump(0.3)
    res.check(d.page.eval(SCOPE + ".ahrs.GPS_Backup_StartDelaySec") == 10, "its wait reads 10 s")
    set_input(d, "ahrs.GPS_Backup_StartDelaySec", "601")
    disabled, why = blocked(d)
    res.check(disabled and "GPS_Backup_StartDelaySec" in why, "a wait above 600 s blocks Save", why)
    set_input(d, "ahrs.GPS_Backup_StartDelaySec", "20")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"GPS_Backup_RBSerial": True, "GPS_Backup_StartDelaySec": 20}, "the backup and its wait are posted",
              json.dumps(body))
    d.shot("settings_ahrs")


# Covers: RB-HLR-DSP-130, RB-HLR-DSP-140
def knobs_test(d, res):
    """Knobs and RB-12: the list ControlSerialDevices, and what /status says of each (main/controlport.go)."""
    knob = "/dev/serial/by-id/usb-Espressif_USB_JTAG_serial_debug_unit_A1:B2-if00"
    row = "(document.querySelector('[ui-view] [ng-model=\"k.Device\"]') || {parentNode: {textContent: ''}}).parentNode.textContent"
    d.srv.rest["/devices/ports"] = [knob]
    res.check(d.page.eval(SCOPE + ".ahrs.ControlSerialDevices.length") == 0, "a new installation has no knob")
    d.page.eval(SCOPE + ".addKnob(); " + SCOPE + ".$apply()")
    d.page.pump(0.6)
    res.check(d.page.eval("Array.from(document.querySelectorAll('#serialPortNames option')).map(o => o.value).join()") == knob,
              "the names that stay the same in another socket are offered")
    for name, reason in (("ttyACM5", "device path"), ("/dev/ttyACM3", "sensor")):   # ttyACM3: ahrs_test's remote sensor
        set_input_nth(d, "k.Device", name)
        disabled, why = blocked(d)
        res.check(disabled and "Knobs" in why and reason in why, "a knob on %s blocks Save" % name, why)
    set_input_nth(d, "k.Device", knob)
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"ControlSerialDevices": [{"Device": knob, "Baud": 115200}]}, "the knob is posted, and nothing else",
              json.dumps(body))
    status = lambda **kv: d.srv.push("/status", dict(d.srv.status, ControlDevices=[dict(
        {"Device": knob, "Opened": False, "UsedBy": "", "AgeMs": -1, "Sentences": 0}, **kv)]))
    for state, text in (({}, "not plugged in"), ({"UsedBy": "GPS"}, "used by: GPS"),
                        ({"Opened": True}, "turn it"), ({"Opened": True, "AgeMs": 65000}, "65 s ago")):
        status(**state)
        d.page.pump(1.2)                 # the page takes one status a second
        res.check(text in d.page.eval(row), "the row says: %s" % text, d.page.eval(row))
    d.page.eval("document.querySelector('[ui-view] [ng-model=\"k.Device\"]').scrollIntoView({block:'center'})")
    d.shot("settings_knobs")
    d.page.eval(SCOPE + ".removeKnob(0); " + SCOPE + ".$apply()")
    before = count(d)
    save(d)
    res.check(posts(d, since=before)[-1] == {"ControlSerialDevices": []}, "removed: the empty list is posted")


# Covers: RB-HLR-CMD-130
def devices_test(d, res):
    """Connected Devices: the RB device on each serial port, from GET /devices (main/rbdsp.go)."""
    panel = lambda: d.page.eval("(function(){var p=Array.from(document.querySelectorAll(%s)).find(p=>p.querySelector("
                                "'.panel-heading').textContent=='Connected Devices');return p?p.innerText:null;})()"
                                % json.dumps(VIEW + ".panel"))
    entry = lambda device, **kv: dict({"device": device, "available": False, "source": "none", "ageMs": -1, "product": 0,
                                       "version": "", "serial": "", "features": "", "protocol": 0, "groups": "0",
                                       "chip": "", "image": ""}, **kv)
    calls = []
    answer = [
        entry("/dev/serialout_nmea0", available=True, source="hello", ageMs=3100, product=2, version="1.7.5",
              serial="F412FA9C1E20", features="TMIAGU", protocol=1, groups="21F", chip="esp32s3",
              image="RB-02-TOUCH-30hz-USB-2.8-20MHz"),
        entry("/dev/ttyACM2", available=True, source="hello", ageMs=100, product=11, version="<b>1.0</b>",
              serial="A1B2C3D4E5F6", protocol=1, groups="2AF0", chip="esp32c3", image="RB-11-C3-GY91-GNSS-USB"),
        entry("/dev/ttyACM3"),
        entry("/dev/ttyACM4", available=True, source="boot", ageMs=90000, product=11, version="0.9.1", serial="B1B2C3D4E5F6",
              image="RB-11-C3-SIM-BENCH")]
    logged = len(d.js_errors())
    res.check(panel() is None, "no Connected Devices when no port is configured", panel())
    d.srv.rest["/devices"] = lambda: calls.append(1) or answer
    tab(d, "Receiver")
    d.page.pump(6)
    res.check(not calls, "the devices are not asked for in another section", "%d calls" % len(calls))
    tab(d, "AHRS")
    d.page.pump(0.6)
    text = panel() or ""
    res.check(all(m in text for m in ("RB-02 1.7.5", "F412FA9C1E20", "RB-02-TOUCH-30hz-USB-2.8-20MHz", "TMIAGU", "esp32s3",
                                      "21F", "/dev/serialout_nmea0", "RB-11", "A1B2C3D4E5F6")),
              "product, version, serial number and model of each device", text)
    res.check("<b>1.0</b>" in text, "a version with HTML in it is shown as text", text)
    res.check("Not available" in text and "/dev/ttyACM3" in text, "a port with no device says so", text)
    res.check(text.count("Older software") == 1 and text.index("0.9.1") < text.index("Older software"),
              "a device known only from its start: the version, and that it can be wrong", text)
    for size in ((480, 480), (800, 480), (1024, 600)):
        d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1], deviceScaleFactor=1, mobile=False)
        d.page.pump(0.3)
        over = d.page.eval("Array.from(document.querySelectorAll(%s)).filter(e => e.scrollWidth > e.clientWidth + 1 || "
                           "e.getBoundingClientRect().right > innerWidth).length" % json.dumps(VIEW + ".addonSettingsDevice"))
        res.check(over == 0, "the devices fit %dx%d" % size, over)
        d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})" % json.dumps(VIEW + ".addonSettingsDevice"))
        d.shot("settings_devices_%dx%d" % size)
    d.page.send("Emulation.clearDeviceMetricsOverride")
    answer[0] = entry("/dev/serialout_nmea0")
    d.page.pump(6)
    text = panel() or ""
    res.check(len(calls) >= 2 and "1.7.5" not in text and "F412FA9C1E20" not in text and text.count("Not available") >= 2,
              "a device gone leaves no old version on the screen", text)
    del d.srv.rest["/devices"]
    d.page.pump(6)
    res.check(panel() is None, "no Connected Devices on a daemon without GET /devices", panel())
    d.srv.rest["/devices"] = []       # answered from here on
    d.page.pump(0.5)
    new = d.js_errors()[logged:]
    res.check(all("status of 404" in e for e in new), "nothing but the browser's own 404 line in the console", new[:2])
    d.devices_refused = len(new)


def trim_test(d, res):
    """Attitude Trim: each press is one POST /trimAHRS (main/ahrstrim.go), not part of Save."""
    tab(d, "AHRS")
    trims = lambda: [p for p, _ in d.srv.posted if p.split("?")[0] == "/trimAHRS"]
    rows = lambda: d.page.eval("Array.from(document.querySelectorAll(%s)).map(e => e.parentElement.innerText"
                               ".replace(/\\s+/g, ' ')).join(' | ')" % json.dumps(VIEW + ".addonSettingsTrim"))
    d.srv.situation.update({"AHRSPitch": 10.04, "AHRSRoll": -0.6, "AHRSSource": "NETWORK"})
    for _ in range(3):
        d.srv.push("/situation", d.srv.situation)
        d.page.pump(0.6)
    text = rows()
    res.check("Pitch +10.0\u00b0" in text and "Roll \u22120.6\u00b0" in text and "trim 0.0\u00b0" in text,
              "the trim shows the attitude and no trim yet", text)
    hint = "document.querySelector(%s).closest('.panel').innerText" % json.dumps(VIEW + ".addonSettingsTrim")
    res.check("comes from NETWORK" in d.page.eval(hint), "it says when the horizon is another source's")
    before, saves = len(trims()), count(d)
    d.srv.post_rest["/trimAHRS"] = lambda body: ({"Pitch": 0.1, "Roll": 0}, 200)
    res.check(press(d, "+0.1"), "the +0.1 button is there")
    res.check(trims()[before:] == ["/trimAHRS?pitch=0.1"], "+0.1 pitch posts one step", trims()[before:])
    res.check("trim +0.1\u00b0" in rows(), "the total answered is shown", rows())
    d.srv.post_rest["/trimAHRS"] = lambda body: ("on the ground only: the aircraft is moving at 95 kt", 409)
    d.page.eval("Array.from(document.querySelectorAll(%s))[4].click()" % json.dumps(VIEW + ".addonSettingsTrim button"))
    d.page.pump(0.4)
    res.check(trims()[before + 1:] == ["/trimAHRS?roll=-1"], "\u22121 roll posts its step", trims()[before + 1:])
    res.check("moving at 95 kt" in d.page.eval(hint) and "trim +0.1\u00b0" in rows(),
              "a refusal shows the daemon's reason and keeps the total", d.page.eval(hint)[:200])
    del d.srv.post_rest["/trimAHRS"]
    res.check(count(d) == saves and d.page.eval(SCOPE + ".state.ahrs.saveStatus") != "modified",
              "a trim saves nothing and leaves the form unmodified")
    d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})" % json.dumps(VIEW + ".addonSettingsTrim"))
    for size in ((480, 480), (800, 480), (1024, 600)):
        d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1], deviceScaleFactor=1, mobile=False)
        d.page.pump(0.4)
        d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})" % json.dumps(VIEW + ".addonSettingsTrim"))
        clipped = d.page.eval("Array.from(document.querySelectorAll(%s)).filter(b => b.scrollWidth > b.clientWidth + 1"
                              " || b.getBoundingClientRect().width < 30).length" % json.dumps(VIEW + ".addonSettingsTrim button"))
        res.check(clipped == 0, "the trim buttons fit at %dx%d" % size, clipped)
        d.shot("settings_trim_%dx%d" % size)
    d.page.send("Emulation.clearDeviceMetricsOverride")
    d.page.pump(0.3)


# Covers: RB-HLR-HDG-150
def check_magnetometer(d, res):
    """Magnetometer: what is stored in words, and the three axis rows posted as one."""
    tab(d, "AHRS")
    text = lambda: d.page.eval("document.querySelector(%s).innerText.replace(/\\s+/g, ' ')" % json.dumps(VIEW + ".addonSettingsMag"))
    conf = lambda js: (d.page.eval("(function(c){ %s })(%s.conf); %s.$apply()" % (js, SCOPE, SCOPE)), d.page.pump(0.3))
    d.srv.status["Mag_Chip"] = "AK8963"
    d.srv.push("/status", d.srv.status)
    d.page.pump(1.2)
    shown = text()
    res.check(d.page.eval("(document.querySelector(%s)||{}).hash" % json.dumps(VIEW + ".addonSettingsMag a")) == "#/addons/magnetometer",
              "a link to the calibration and the discovery")
    res.check("AK8963" in shown, "the chip in use", shown)
    res.check("stored, no date" in shown and "\u2212Y +X +Z, never checked on this unit" in shown,
              "a calibration without a date, and axes nobody checked", shown)
    conf("c.MagCalibrated = {Time: '2026-12-25T10:20:30Z', TimeFromGPS: false}; c.MagAxisMappingSource = 'discovered';"
         "c.MagAxisMappingX = [0.9848, 0.1736, 0]; c.MagAxisMappingY = [-0.1736, 0.9848, 0]; c.MagAxisMappingZ = [0, 0, 1];")
    shown = text()
    res.check("2026-12-25 10:20 UTC (clock not set by GPS)" in shown and "+X +Y +Z turned 10\u00b0, found by RB-01" in shown,
              "the date, and axes found at an angle", shown)
    conf("c.MagAxisMappingZ = [0, 0, -1]; c.MagCalibration.MagMaxX = -99999;")
    shown = text()
    res.check("none: no magnetic heading" in shown and "not usable" in shown, "no calibration and a mirror image are said", shown)

    axes = "ahrs.MagAxes[$index]"
    select_text(d, axes, "\u2212Y", nth=1)
    disabled, why = blocked(d)
    res.check(disabled and "used twice" in why, "an axis used twice blocks Save", why)
    select_text(d, axes, "\u2212X", nth=1)
    disabled, why = blocked(d)
    res.check(disabled and "mirror" in why, "a mirror image blocks Save", why)
    select_text(d, axes, "as found", nth=1)
    disabled, why = blocked(d)
    res.check(disabled and "all three" in why, "two of three block Save", why)
    select_text(d, axes, "\u2212X", nth=1)
    select_text(d, axes, "\u2212Z", nth=2)
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"MagAxisMappingX": [0, -1, 0], "MagAxisMappingY": [-1, 0, 0], "MagAxisMappingZ": [0, 0, -1]},
              "the three rows are posted together, alone", json.dumps(body))
    set_input(d, "ahrs.GLimits", "-1.7 4.4")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(list(body) == ["GLimits"], "another edit leaves the rows alone", json.dumps(body))
    for size in ((480, 480), (1024, 600)):
        d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1], deviceScaleFactor=1, mobile=False)
        d.page.pump(0.4)
        d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})" % json.dumps(VIEW + ".addonSettingsMag"))
        d.shot("settings_magnetometer_%dx%d" % size)
    d.page.send("Emulation.clearDeviceMetricsOverride")
    d.page.pump(0.3)


def offsets_test(d, res):
    """Installation Offsets: Quorum_Offsets by hand and from a flight log (GET /quorum/offsets)."""
    tab(d, "AHRS")
    panel = "Array.from(document.querySelectorAll(%s)).find(p => p.innerText.includes('Installation Offsets'))" % json.dumps(VIEW + ".panel")
    offs = lambda: json.loads(d.page.eval("JSON.stringify(%s.ahrs.Quorum_Offsets.map(o => [o.Source, o.Pitch, o.Roll, o.Heading, o.AltitudeFt, o.AirspeedKt]))" % SCOPE))
    def field(source, label, value):
        d.page.eval("(function(){var b=Array.from(%s.querySelectorAll('.addonSettingsOffsets')).find(b=>b.innerText.includes(%s));"
                    "var i=Array.from(b.querySelectorAll('label')).find(l=>l.innerText.startsWith(%s)).querySelector('input');"
                    "i.value=%s; i.dispatchEvent(new Event('input',{bubbles:true}));})()"
                    % (panel, json.dumps(source), json.dumps(label), json.dumps(value)))
        d.page.pump(0.3)
    listed = json.loads(d.page.eval("JSON.stringify(%s.ahrs.AttitudeSourcePriority.filter(s => s))" % SCOPE))
    res.check([o[0] for o in offs()] == listed == ["INTERNAL", "RB-SERIAL", "NETWORK", "SERIAL:/dev/ttyACM3"],
              "every source of the priority list has a row", json.dumps(offs()))
    res.check(d.page.eval(SCOPE + ".state.ahrs.saveStatus") != "modified", "the empty rows are not a change")
    labels = d.page.eval("Array.from(%s.querySelectorAll('.addonSettingsOffsets')).map(b => b.querySelectorAll('input').length).join()" % panel)
    res.check(labels == "5,5,4,5", "the EFIS has no heading offset: its heading is never compared", labels)
    field("Internal IMU", "Pitch", "31")
    disabled, why = blocked(d)
    res.check(disabled and "Internal IMU, Pitch" in why, "an offset beyond its limit blocks Save", why)
    field("Internal IMU", "Pitch", "-4")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"Quorum_Offsets": [{"Source": "INTERNAL", "Roll": 0, "Pitch": -4, "Heading": 0, "AltitudeFt": 0, "AirspeedKt": 0}]},
              "only the sources with an offset are posted, and nothing else", json.dumps(body))

    # The measurement fills the form and saves nothing
    field("Internal IMU", "Heading", "2")
    field("Network", "Altitude", "15")
    d.srv.rest["/quorum/offsets"] = {
        "Log": "flightlog-20261224100000.0001.sqlite", "Reference": "NETWORK",
        "Sources": [{"Source": "INTERNAL", "Pitch": -3.8, "Roll": 0.1, "Heading": None, "AltitudeFt": 70, "AirspeedKt": None, "Samples": 1805},
                    {"Source": "RB-SERIAL", "Pitch": -4.8, "Roll": -1.1, "Heading": None, "AltitudeFt": None, "AirspeedKt": None, "Samples": 772}],
        "Refused": ["RB-SERIAL altitude: not steady, it varies by 720"]}
    before = count(d)
    res.check(d.page.eval(SCOPE + ".offsetMeasure.reference") == "NETWORK", "the EFIS is the default reference")
    res.check(press(d, "Measure from Last Flight"), "the measure button is there")
    res.check(offs() == [["INTERNAL", -3.8, 0.1, 2, 70, 0], ["RB-SERIAL", -4.8, -1.1, 0, 0, 0], ["NETWORK", 0, 0, 0, 0, 0],
                         ["SERIAL:/dev/ttyACM3", 0, 0, 0, 0, 0]],
              "measured values fill the form, unmeasured ones stay, the reference is zeroed", json.dumps(offs()))
    text = d.page.eval(panel + ".innerText")
    res.check("flightlog-20261224100000.0001.sqlite, not saved yet" in text and "Internal IMU: 30 min" in text
              and "Left out, RB-SERIAL altitude: not steady" in text, "it says the log, the time and what was left out", text[:400])
    res.check(count(d) == before and d.page.eval(SCOPE + ".state.ahrs.saveStatus") == "modified", "nothing is saved until Save")
    for size in ((480, 480), (800, 480), (1024, 600)):
        d.page.send("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1], deviceScaleFactor=1, mobile=False)
        d.page.pump(0.4)
        d.page.eval(panel + ".scrollIntoView({block:'start'})")
        wide = d.page.eval("(function(p){return p.scrollWidth - p.clientWidth;})(%s)" % panel)
        res.check(wide <= 1, "the offsets fit at %dx%d" % size, wide)
        d.shot("settings_offsets_%dx%d" % size)
    d.page.send("Emulation.clearDeviceMetricsOverride")
    d.page.pump(0.3)
    save(d)
    body = posts(d, since=before)[-1]
    res.check([o["Source"] for o in body.get("Quorum_Offsets", [])] == ["INTERNAL", "RB-SERIAL"], "Save posts them", json.dumps(body))
    del d.srv.rest["/quorum/offsets"]
    press(d, "Measure from Last Flight")
    res.check("Not measured" in d.page.eval(panel + ".innerText"), "a failure is said")
    for o in ("Internal IMU", "RB-02"):
        for f in ("Pitch", "Roll", "Heading", "Altitude"):
            field(o, f, "0")
    before = count(d)
    save(d)
    res.check(posts(d, since=before)[-1] == {"Quorum_Offsets": []}, "all zero posts an empty list")


def receiver_test(d, res):
    """Ownship, traffic and the serial outputs."""
    tab(d, "Receiver")
    set_input(d, "receiver.WatchList", "LIRU LIR")
    disabled, why = blocked(d)
    res.check(disabled and "Watch list" in why, "a malformed watch list blocks Save", why)
    set_input(d, "receiver.WatchList", "liru lira")
    set_input(d, "receiver.OwnshipModeS", "123456,abcdef")
    set_input(d, "receiver.PPM", "-3")
    select_text(d, "receiver.Dump1090Gain", "43.4")
    toggle(d, "receiver.EstimateBearinglessDist")

    ports = d.page.eval("document.querySelectorAll(%s).length"
                        % json.dumps(VIEW + "select[ng-model='serial.Baud']"))
    res.check(ports == len(d.srv.settings.get("SerialOutputs", {})),
              "every serial output port is offered", "%d ports" % ports)
    if ports:
        select_text(d, "serial.Baud", "115200 baud", nth=0)
        select_text(d, "serial.Capability", "GDL90", nth=ports - 1)
        set_input_nth(d, "serial.DumpFile", "serialout.log", nth=0)
        disabled, why = blocked(d)
        res.check(disabled and "dump file" in why, "a relative dump file path blocks Save", why)
        set_input_nth(d, "serial.DumpFile", " /var/log/serialout0.log ", nth=0)
        select_text(d, "serial.InputProtocol", "Input: $RBATT (sensor data and messages)", nth=0)

    before = count(d)
    save(d)
    bodies = posts(d, since=before)
    serial = [b["SerialOutput"] for b in bodies if "SerialOutput" in b]
    settings = [b for b in bodies if "SerialOutput" not in b]
    res.check(len(serial) == (2 if ports > 1 else ports),
              "each changed port is posted on its own, as the daemon takes them",
              "%d posts" % len(serial))
    res.check(all(sorted(s.keys()) == ["Baud", "Capability", "DeviceString", "DumpFile", "InputProtocol"] for s in serial),
              "a port is posted with the fields the daemon reads")
    if ports:
        dumps = [s["DumpFile"] for s in serial]
        res.check(dumps[0] == "/var/log/serialout0.log" and all(p == "" for p in dumps[1:]),
                  "the dump file is posted trimmed, and empty (off) where not set", json.dumps(dumps))
        protos = [s["InputProtocol"] for s in serial]
        res.check(protos[0] == 1 and all(p == 0 for p in protos[1:]),
                  "the input protocol is posted as a number, 0 (none) where not set", json.dumps(protos))
    known_ports = list(d.srv.settings.get("SerialOutputs", {}))
    res.check(all(s["DeviceString"] in known_ports for s in serial),
              "only ports the daemon reported are posted (an unknown one panics it)")
    body = settings[-1]
    res.check(body.get("OwnshipModeS") == "123456,ABCDEF" and body.get("WatchList") == "LIRU LIRA",
              "identifiers are posted upper case, as the daemon stores them", json.dumps(body))
    res.check(body.get("PPM") == -3 and body.get("Dump1090Gain") == 43.4 and
              body.get("EstimateBearinglessDist") is True,
              "the receiver settings are posted with their values", json.dumps(body))

    # Nothing changed since: Save must not write the settings again.
    before = count(d)
    save(d)
    res.check(count(d) == before, "saving an unchanged section posts nothing",
              posts(d, since=before))
    d.shot("settings_receiver")

    if ports:
        # A serial output saved as Input: $RBATT is an input of RB-02 serial on its own:
        # the AHRS section then saves with no device, and refuses the same port as device.
        port = serial[0]["DeviceString"]
        tab(d, "AHRS")
        set_input(d, "ahrs.AttitudeSerialInDevice", port)
        disabled, why = blocked(d)
        res.check(disabled and "already" in why, "the $RBATT port as RB-02 device too blocks Save", why)
        set_input(d, "ahrs.AttitudeSerialInDevice", "")
        disabled, why = blocked(d)
        res.check(not disabled, "RB-02 serial fed by a $RBATT serial output saves with no device", why)
        before = count(d)
        save(d)
        body = posts(d, since=before)[-1]
        res.check(body.get("AttitudeSerialInDevice") == "" and "RB-SERIAL" in body.get("AttitudeSourcePriority", ["RB-SERIAL"]),
                  "the empty device is posted, RB-02 serial kept", json.dumps(body))
        messages_port_test(d, res)


# Covers: RB-HLR-CMD-130
def messages_port_test(d, res):
    """A port with a display: messages only, no sensor data."""
    tab(d, "Receiver")
    select_text(d, "serial.InputProtocol", "Input: messages only (displays)", nth=0)
    before = count(d)
    save(d)
    sent = [b["SerialOutput"]["InputProtocol"] for b in posts(d, since=before) if "SerialOutput" in b]
    res.check(sent == [2], "messages only is posted as the number 2", json.dumps(sent))
    d.show("emsegt", None)  # another page, and back: read again from the daemon
    d.show("addons/settings", VIEW + ".addonSettingsTabs", timeout=25)
    tab(d, "Receiver")
    d.page.pump(0.5)
    shown = d.page.eval("(e => e.options[e.selectedIndex].textContent)(document.querySelector(%s))"
                        % json.dumps(VIEW + "select[ng-model='serial.InputProtocol']"))
    res.check("messages only" in shown, "and read back as messages only", shown)
    res.check(d.page.eval(SCOPE + ".rbattSerialOutputs()") == [], "a port for messages is no input of attitude",
              d.page.eval(SCOPE + ".rbattSerialOutputs()"))
    select_text(d, "serial.InputProtocol", "Input: $RBATT (sensor data and messages)", nth=0)
    save(d)


def hardware_test(d, res):
    """The receivers, sensors and features the daemon runs."""
    tab(d, "Hardware")
    res.check(d.page.eval("document.querySelectorAll(%s).length" % json.dumps(VIEW + "ui-switch")) > 15,
              "the hardware switches are shown")
    res.check(d.page.eval("!!document.querySelector(%s)" % json.dumps(VIEW + "[ng-model='hardware.PWMDutyMin']"))
              == bool(d.page.eval(SCOPE + ".hardware.IMU_Sensor_Enabled")),
              "the fan duty is offered only with the AHRS sensor on")

    # An input that fails its own min/max leaves the model undefined; posting
    # that would coerce to 0 and silently stop the fan.
    set_input(d, "hardware.PWMDutyMin", "120")
    disabled, why = blocked(d)
    res.check(disabled and "PWMDutyMin" in why, "an out-of-range number blocks Save", why)
    set_input(d, "hardware.PWMDutyMin", "30")

    was = d.page.eval(SCOPE + ".hardware.AIS_Enabled")
    toggle(d, "hardware.AIS_Enabled")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"AIS_Enabled": not was, "PWMDutyMin": 30},
              "only the keys that changed are posted", json.dumps(body))
    res.check(isinstance(body["AIS_Enabled"], bool), "a switch is posted as a boolean")

    airspeed_test(d, res)

    was = d.page.eval(SCOPE + ".hardware.MS4525DO_Enabled")
    toggle(d, "hardware.MS4525DO_Enabled")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"MS4525DO_Enabled": not was},
              "the airspeed sensor switch posts MS4525DO_Enabled", json.dumps(body))
    terrain_test(d, res)
    d.shot("settings_hardware")


def terrain_test(d, res):
    """The terrain function's stratux.conf keys (main/terrain.go), in Hardware."""
    if not d.page.eval(SCOPE + ".hardware.Terrain_Enabled"):
        toggle(d, "hardware.Terrain_Enabled")
    res.check(d.page.eval("!!document.querySelector(%s)" % json.dumps(VIEW + "[ng-model='hardware.Terrain_Alerts_MinSpeedKmh']")),
              "the terrain alert settings are shown while the function is on")
    set_input(d, "hardware.Terrain_Alerts_MinSpeedKmh", "600")
    disabled, why = blocked(d)
    res.check(disabled and "Terrain" in why, "a minimum speed above 500 km/h blocks Save", why)
    set_input(d, "hardware.Terrain_Alerts_MinSpeedKmh", "180")
    was = d.page.eval(SCOPE + ".hardware.Terrain_Alerts_Enabled")
    toggle(d, "hardware.Terrain_Alerts_Enabled")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body.get("Terrain_Alerts_MinSpeedKmh") == 180 and body.get("Terrain_Alerts_Enabled") == (not was)
              and isinstance(body.get("Terrain_Alerts_Enabled"), bool),
              "the terrain settings post as the daemon reads them", json.dumps(body))


def airspeed_test(d, res):
    """The pitot sensor's scale and zero (main/airspeed.go). The fixture's daemon
    predates AirspeedScale, so the form must read it as 1 and not post it unasked;
    the zero offset is measured by POST /calibrateAirspeed, never posted."""
    res.check(d.page.eval(SCOPE + ".hardware.MS4525DO_Enabled") is True,
              "the fixture has the airspeed sensor on")
    res.check(d.page.eval(SCOPE + ".hardware.AirspeedScale") == 1,
              "no AirspeedScale in stratux.conf reads as 1",
              d.page.eval(SCOPE + ".hardware.AirspeedScale"))

    for bad in ("0", "1.6"):
        set_input(d, "hardware.AirspeedScale", bad)
        disabled, why = blocked(d)
        res.check(disabled and ("AirspeedScale" in why or "Airspeed scale" in why),
                  "an airspeed scale of %s blocks Save" % bad, why)

    set_input(d, "hardware.AirspeedScale", "1.04")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"AirspeedScale": 1.04}, "the airspeed scale posts only AirspeedScale, a number",
              json.dumps(body))

    # The daemon averages 2 s, saves the offset and serves it on /getSettings.
    d.srv.settings["AirspeedZeroOffset"] = 17.6
    zeros = lambda: sum(1 for p, _ in d.srv.posted if p.split("?")[0] == "/calibrateAirspeed")
    before = zeros()
    res.check(press(d, "Zero Airspeed"), "the Zero Airspeed button is there")
    d.page.pump(3.2)
    res.check(zeros() == before + 1, "Zero Airspeed posts /calibrateAirspeed once")
    msg = d.page.eval(SCOPE + ".airspeedZero.message")
    res.check("17.6 Pa" in msg, "the new zero offset is shown", msg)
    res.check(d.page.eval(SCOPE + ".state.hardware.saveStatus") != "modified",
              "zeroing leaves the hardware section unmodified",
              d.page.eval(SCOPE + ".state.hardware.saveStatus"))
    d.page.eval("document.querySelector(%s).scrollIntoView({block:'center'})"
                % json.dumps(VIEW + "[ng-model='hardware.AirspeedScale']"))
    d.shot("settings_airspeed")
    set_input(d, "hardware.AirspeedScale", "1")
    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(body == {"AirspeedScale": 1}, "the zero offset is never posted back", json.dumps(body))


def switchboard_test(d, res):
    """Switches: the tiles of the Switchboard plate, posted as one list."""
    tab(d, "Switchboard")
    fixture = d.srv.settings.get("Switches", [])
    n = d.page.eval(SCOPE + ".switchboard.Switches.length")
    res.check(n == len(fixture) and n > 0, "every switch of stratux.conf is listed", "%d of %d" % (n, len(fixture)))
    rows = d.page.eval("Array.from(document.querySelectorAll(%s)).map(r=>r.textContent.replace(/\\s+/g,' ').trim())"
                       % json.dumps(VIEW + ".addonSettingsSwitches tr"))
    toggles = [r for r in rows if "Display toggle" in r]
    res.check(len(toggles) == sum(1 for f in fixture if f["Type"] == 5) and "Audio: Beeper" in toggles[0],
              "a display toggle is shown as the Audio switch it flips", toggles[:1])

    d.page.eval("document.querySelectorAll(%s)[1].click()" % json.dumps(VIEW + ".addonSettingsSwitches tr"))
    d.page.pump(0.3)
    set_input(d, "switchItem().Name", "")
    disabled, why = blocked(d)
    res.check(disabled and "name is empty" in why, "a switch with no name blocks Save", why)
    set_input(d, "switchItem().Name", "DSP OFF")

    click_icon(d, "fa-plus", panel="Switches")
    res.check(d.page.eval(SCOPE + ".edit.selectedSwitch") == n and
              d.page.eval(SCOPE + ".switchItem().Type") == 2,
              "a new switch is a command, selected for editing")
    disabled, why = blocked(d)
    res.check(disabled and "command is empty" in why, "a command switch with no command blocks Save", why)
    set_input(d, "switchItem().Uri", "amixer sset Speaker 25%")
    select_text(d, "switchItem().Type", "Display toggle")
    res.check(d.page.eval(SCOPE + ".switchItem().Uri") == "AUDIO_STATUS",
              "turning it into a display toggle picks a toggle instead of the command",
              d.page.eval(SCOPE + ".switchItem().Uri"))
    select_text(d, "switchItem().Uri", "Alert Sounds")
    click_icon(d, "fa-arrow-up", panel="Switch %d:" % (n + 1))
    res.check(d.page.eval(SCOPE + ".edit.selectedSwitch") == n - 1 and
              d.page.eval(SCOPE + ".switchboard.Switches[%d].Uri" % (n - 1)) == "AUDIO_STATUS_ALARMS",
              "a switch can be moved up the list")
    d.shot("settings_switchboard")

    before = count(d)
    save(d)
    body = posts(d, since=before)[-1]
    res.check(list(body.keys()) == ["Switches"] and len(body["Switches"]) == n + 1,
              "the whole list is posted as Switches", json.dumps(body)[:80])
    bad = [item for item in body["Switches"]
           if sorted(item.keys()) != sorted(SWITCH_FIELDS) or
           any(isinstance(item[k], bool) or not isinstance(item[k], t) for k, t in SWITCH_FIELDS.items())]
    res.check(not bad, "each switch is posted with the fields and types the daemon asserts", bad[:1])
    res.check(body["Switches"][n - 1] == {"Name": "NEW", "Type": 5, "Uri": "AUDIO_STATUS_ALARMS"},
              "the new switch is posted where it was moved", body["Switches"][n - 1])
    res.check(badge(d) == "SAVED", "saving the switches reports success", badge(d))
    before = count(d)
    save(d)
    res.check(count(d) == before, "saving unchanged switches posts nothing")


def audio_flags(d):
    return d.page.eval("[%s].map(k=>window.localStorage.getItem(k))" % ",".join(json.dumps(k) for k in AUDIO_FLAGS))


def audio_toggle(d, index):
    d.page.eval("(function(){var e=document.querySelectorAll(%s)[%d]; (e.querySelector('.switch')||e).click();})()"
                % (json.dumps(VIEW + "ui-switch[ng-model='audio[flag.key]']"), index))
    d.page.pump(0.3)


def audio_test(d, res):
    """Audio: the display's sound switches, kept in localStorage."""
    tab(d, "Audio")
    stored = audio_flags(d)
    shown = d.page.eval("[%s].map(k=>%s.audio[k])" % (",".join(json.dumps(k) for k in AUDIO_FLAGS), SCOPE))
    res.check(shown == [audio_flag_on(k, v) for k, v in zip(AUDIO_FLAGS, stored)],
              "the switches show what this display has stored, the callout flags on when never written",
              "%s vs %s" % (shown, stored))
    res.check(d.page.eval("document.querySelectorAll(%s).length"
                          % json.dumps(VIEW + "ui-switch[ng-model='audio[flag.key]']")) == len(AUDIO_FLAGS),
              "one switch per audio flag")
    want = [not v for v in shown]
    for index, flip in enumerate(want):
        if flip != shown[index]:
            audio_toggle(d, index)
    res.check(badge(d) == "MODIFIED", "an audio edit is flagged as unsaved", badge(d))
    res.check(audio_flags(d) == stored, "nothing is stored before Save", audio_flags(d))
    d.shot("settings_audio")

    before = count(d)
    save(d)
    res.check(count(d) == before, "the audio switches post nothing to the daemon")
    res.check(audio_flags(d) == ["true" if v else "false" for v in want],
              "Save stores the flags as the services read them", audio_flags(d))
    res.check(badge(d) == "SAVED", "saving the audio switches reports success", badge(d))
    volume = d.page.eval("window.gMeterBuzzerPlayer ? window.gMeterBuzzerPlayer.volume : null")
    res.check(volume == (75 if want[0] else 0), "the beeper volume follows at once, no reload", volume)

    press(d, "Reload")
    res.check(d.page.eval("[%s].map(k=>%s.audio[k])" % (",".join(json.dumps(k) for k in AUDIO_FLAGS), SCOPE)) == want,
              "Reload reads the stored flags back")
    # The Switchboard's display toggle flips the same flag the panel shows.
    d.page.eval("window.localStorage.setItem('Display_Audio_Alerts_Enabled', %s)" % json.dumps("false" if want[2] else "true"))
    press(d, "Reload")
    res.check(d.page.eval(SCOPE + ".audio.Display_Audio_Alerts_Enabled") == (not want[2]),
              "a flag flipped elsewhere shows on Reload")


# The attitude colour templates, as js/global.js lists them (sky, ground, symbol).
ATTITUDE_TEMPLATES = {"classic": ("#20a8e0", "#803000", "#ff0000"),
                      "highcontrast": ("#28b4f0", "#5a2400", "#ffff00"),
                      "pfd": ("#1c64c8", "#7c4f26", "#ffd200")}

# What a fresh .attitude box paints with: the CSS variables after every rule.
ATTITUDE_VARS = ("(function(){var e=document.createElement('div'); e.className='attitude';"
                 " document.body.appendChild(e); var c=getComputedStyle(e);"
                 " var v=['--attitude-sky','--attitude-ground','--attitude-symbol']"
                 ".map(k=>c.getPropertyValue(k).trim().toLowerCase()); e.remove(); return v;})()")


def display_test(d, res):
    """Display: the attitude colours of this display, a template or custom, in localStorage."""
    d.page.eval("window.localStorage.removeItem('Display_Attitude_Colors')")
    tab(d, "Display")
    press(d, "Reload")
    shown = d.page.eval(SCOPE + ".display")
    res.check(shown.get("template") == "classic" and
              (shown["sky"], shown["ground"], shown["symbol"]) == ATTITUDE_TEMPLATES["classic"],
              "a display that never chose shows RB Classic, the RB-02 colours", shown)
    res.check(d.page.eval(ATTITUDE_VARS) == list(ATTITUDE_TEMPLATES["classic"]),
              "and the attitude paints with it", d.page.eval(ATTITUDE_VARS))
    res.check(d.page.eval("document.querySelectorAll(%s).length" % json.dumps(VIEW + ".attitude-template"))
              == len(ATTITUDE_TEMPLATES), "one button per template")

    press(d, "High Contrast")
    res.check(badge(d) == "MODIFIED", "picking a template is flagged as unsaved", badge(d))
    res.check(d.page.eval(ATTITUDE_VARS) == list(ATTITUDE_TEMPLATES["classic"]),
              "the attitude does not change before Save", d.page.eval(ATTITUDE_VARS))
    before = count(d)
    save(d)
    res.check(count(d) == before, "the colours post nothing to the daemon")
    stored = json.loads(d.page.eval("window.localStorage.getItem('Display_Attitude_Colors')") or "{}")
    res.check(stored.get("template") == "highcontrast", "Save stores the template in this browser", stored)
    res.check(d.page.eval(ATTITUDE_VARS) == list(ATTITUDE_TEMPLATES["highcontrast"]),
              "the attitude repaints at once, no reload", d.page.eval(ATTITUDE_VARS))
    d.shot("settings_display")

    set_input_nth(d, "display[field.key]", "#123456", 0)
    res.check(d.page.eval(SCOPE + ".display.template") == "custom", "a colour set by hand makes it custom",
              d.page.eval(SCOPE + ".display.template"))
    save(d)
    res.check(d.page.eval(ATTITUDE_VARS) == ["#123456"] + list(ATTITUDE_TEMPLATES["highcontrast"][1:]),
              "a custom colour paints", d.page.eval(ATTITUDE_VARS))
    set_input_nth(d, "display[field.key]", ATTITUDE_TEMPLATES["highcontrast"][0], 0)
    res.check(d.page.eval(SCOPE + ".display.template") == "highcontrast",
              "setting a template's colours back finds the template", d.page.eval(SCOPE + ".display.template"))

    d.page.eval("window.localStorage.setItem('Display_Attitude_Colors', '{\"template\":\"custom\",\"sky\":\"red\"}')")
    press(d, "Reload")
    res.check(d.page.eval(SCOPE + ".display.template") == "classic",
              "an unreadable stored value falls back to RB Classic", d.page.eval(SCOPE + ".display"))
    d.page.eval("window.localStorage.setItem('Display_Attitude_Colors', '{\"template\":\"pfd\"}')")
    press(d, "Reload")
    save(d)
    res.check(d.page.eval(ATTITUDE_VARS) == list(ATTITUDE_TEMPLATES["pfd"]),
              "a template name alone is enough", d.page.eval(ATTITUDE_VARS))
    d.page.eval("window.localStorage.removeItem('Display_Attitude_Colors')")
    display_name_check(d, res)


# Covers: RB-HLR-DSP-122
def display_default_check(d, res):
    """Display: "This display is the default", in localStorage and in the heartbeat."""
    stored = "window.localStorage.getItem('displayDefault')"
    hint = "Array.from(document.querySelectorAll('[ui-view] .addonSettingsHint')).map(e => e.innerText).join(' ')"
    own = d.srv.heartbeats[-1][1]["id"]
    entry = lambda name, on, age: {"name": name, "default": on, "ageMs": age}
    d.srv.rest["/display"] = {own: entry("Tablet sx", True, 10), "b": entry("primario", True, 9000),
                              "c": entry("off", False, 10), "e": entry("gone", True, 26000)}
    tab(d, "Audio")
    tab(d, "Display")
    d.page.pump(0.5)
    res.check(d.page.eval(SCOPE + ".display.displayDefault") is False and "Also default" not in d.page.eval(hint),
              "a display is not the default until the pilot says so")
    d.page.eval(SCOPE + ".display.displayDefault = true; " + SCOPE + ".$apply()")
    d.page.pump(0.3)
    text = d.page.eval(hint)
    res.check("Also default: primario. Both will move." in text and "nothing on this settings page" in text,
              "the other default display is named: not this one, one that is off, or one gone", text)
    d.page.eval("document.querySelector('[ui-view] [ng-model=\"display.displayDefault\"]').scrollIntoView({block:'center'})")
    d.shot("settings_display_default")
    save(d)
    d.page.pump(1.6)
    res.check(d.page.eval(stored) == "true" and d.srv.heartbeats[-1][1]["default"] is True,
              "saved: kept in this browser, and in the heartbeat", d.page.eval(stored))
    press(d, "Reload")
    res.check(d.page.eval(SCOPE + ".display.displayDefault") is True, "still on after a reload")
    d.page.eval(SCOPE + ".display.displayDefault = false; " + SCOPE + ".$apply()")
    save(d)
    res.check(d.page.eval(stored) is None, "switched off: removed", d.page.eval(stored))
    d.srv.rest["/display"] = d.srv.displays


# Covers: RB-HLR-DSP-060
def display_name_check(d, res):
    """Display: the name, in localStorage as the voice filter and the heartbeat read it."""
    stored = "window.localStorage.getItem('displayName')"
    d.page.eval("window.localStorage.setItem('displayName', 'secondario')")
    press(d, "Reload")
    res.check(d.page.eval(SCOPE + ".display.displayName") == "secondario",
              "the name set before, by the old Voice buttons too, is shown")
    colours = d.page.eval("window.localStorage.getItem('Display_Attitude_Colors')")
    before = count(d)
    set_input(d, "display.displayName", "  Tablet sx ")
    res.check(badge(d) == "MODIFIED" and d.page.eval(stored) == "secondario",
              "a typed name waits for Save", (badge(d), d.page.eval(stored)))
    save(d)
    res.check(d.page.eval(stored) == "Tablet sx", "Save stores it, outer spaces removed", d.page.eval(stored))
    res.check(count(d) == before, "the name posts nothing to the daemon")
    d.page.pump(1.6)
    sent = d.srv.heartbeats[-1][1]["name"]
    res.check(sent == "Tablet sx", "the heartbeat carries it at once, no reload", sent)
    display_default_check(d, res)
    set_input(d, "display.displayName", "")
    save(d)
    res.check(d.page.eval(stored) is None, "an empty name removes it", d.page.eval(stored))
    res.check(json.loads(d.page.eval("window.localStorage.getItem('Display_Attitude_Colors')"))["template"] == "classic"
              if colours is None else d.page.eval("window.localStorage.getItem('Display_Attitude_Colors')") == colours,
              "the colours stay as they were")
    d.page.eval("window.localStorage.removeItem('Display_Attitude_Colors')")


# GET /cloud/status as main/cloud.go answers it, connected and refused.
CLOUD_TOKEN = "eyJhbGciOiJIUzI1NiJ9.eyJhdWQiOiJJLVRFU1QifQ.c2ln"
CLOUD_OK = {
    "configPath": "/boot/firmware/rb/rb-cloud.json", "configFound": True, "configError": "",
    "configTime": 1764500000, "deviceId": "I-TEST", "baseUrl": "https://app.example/api",
    "placeholders": [],
    "token": {"masked": "eyJh…c2ln", "demo": False, "valid": True, "audience": ["I-TEST"],
              "expires": 4102444800, "expired": False, "role": "device", "audienceMismatch": False},
    "checked": True, "connected": True, "httpStatus": 200, "error": "", "latencyMs": 180,
    "checkedAt": 1764676800, "flightsCount": 12, "lastFlight": "flightlog-20261129.sqlite",
    "lastModified": "2026-11-29T18:02:11", "uploaderService": "active",
}
CLOUD_REFUSED = dict(CLOUD_OK, connected=False, httpStatus=401, flightsCount=0, lastFlight="",
                     error="HTTP 401: Invalid or expired token: Token expired",
                     token=dict(CLOUD_OK["token"], expired=True, expires=1700000000))


def cloud_test(d, res):
    """Cloud: rb-cloud.json and the connection, read-only, checked on every visit."""
    calls = []
    answer = {"body": CLOUD_OK}
    d.srv.rest["/cloud/status"] = lambda: calls.append(1) or answer["body"]
    flights = cloud_flights_backend(d)
    res.check(not calls, "the cloud check is not run until its tab is opened")
    before = len(d.srv.posted)
    tab(d, "Cloud")
    d.page.pump(0.6)
    res.check(len(calls) == 1, "opening the tab checks the connection", "%d calls" % len(calls))
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("CONNECTED" in text and "NOT CONNECTED" not in text, "a working setup reads CONNECTED", text[:120])
    res.check("I-TEST" in text and "https://app.example/api" in text and "12" in text,
              "the device, server and flight count are shown")
    res.check(CLOUD_TOKEN not in text and "eyJh…c2ln" in text, "only the masked token is shown")
    buttons = d.page.eval("Array.from(document.querySelectorAll(%s)).map(b=>b.textContent.trim())"
                          % json.dumps(VIEW + ".addonSettings button:not(.addonSettingsTabs button)"))
    res.check("Save" not in buttons and "Check Now" in buttons and "Save and Check" in buttons,
              "no file Save on a status page: a Check Now and the editor's own Save and Check", buttons)
    d.shot("settings_cloud")

    answer["body"] = CLOUD_REFUSED
    press(d, "Check Now")
    d.page.pump(0.6)
    res.check(len(calls) == 2, "Check Now asks again", "%d calls" % len(calls))
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("NOT CONNECTED" in text and "Token expired" in text and "EXPIRED" in text,
              "a refused token reads NOT CONNECTED with the server's reason", text[:160])
    res.check(len(d.srv.posted) == before, "the cloud tab posts nothing until Save and Check")
    cloud_editor_test(d, res, answer)
    cloud_flights_test(d, res, flights)


def cloud_save_button(d):
    return d.page.eval("(function(){var b=Array.from(document.querySelectorAll(%s))"
                       ".find(b=>b.textContent.includes('Save and Check')); return b ? b.disabled : null;})()"
                       % json.dumps(VIEW + ".addonSettings button"))


def cloud_editor_test(d, res, answer):
    """Cloud: the aircraft name and a pasted token, posted to /cloud/config."""
    res.check(d.page.eval(SCOPE + ".cloudEdit.deviceId") == "I-TEST", "the aircraft name starts from rb-cloud.json")
    res.check(cloud_save_button(d) is True, "nothing typed: Save and Check is off")
    placeholder = d.page.eval("document.querySelector(%s).placeholder" % json.dumps(VIEW + "#cloudToken"))
    res.check("keep the current token" in placeholder, "an empty token box keeps the current token", placeholder)

    bodies = []
    reply = {"payload": {"error": "this token is for X-ABCD, not I-NEW"}, "status": 400}
    d.srv.post_rest["/cloud/config"] = lambda body: bodies.append(json.loads(body)) or (reply["payload"], reply["status"])
    other = "eyJhbGciOiJIUzI1NiJ9.eyJhdWQiOiJJLVJWRFgifQ.c2ln"
    set_input(d, "cloudEdit.deviceId", "I-NEW")
    set_input(d, "cloudEdit.token", "  " + other[:20] + "\n" + other[20:] + "\n")
    res.check(cloud_save_button(d) is False, "a pasted token turns Save and Check on")
    press(d, "Save and Check")
    d.page.pump(0.6)
    res.check(len(bodies) == 1 and bodies[0]["device_id"] == "I-NEW" and other in bodies[0]["authorization"].replace("\n", ""),
              "the aircraft and the token are posted", bodies)
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("NOT SAVED" in text and "this token is for X-ABCD, not I-NEW" in text,
              "a refused token reads NOT SAVED with the daemon's reason", text[-400:])
    res.check(d.page.eval(SCOPE + ".cloudEdit.token").strip() != "", "a refused token stays in the box to fix")

    good = "eyJhbGciOiJIUzI1NiJ9.eyJhdWQiOiJJLU5FVyJ9.c2ln"
    saved = dict(CLOUD_OK, deviceId="I-NEW", token=dict(CLOUD_OK["token"], audience=["I-NEW"], masked="eyJh…c2lm"))
    reply.update(payload=saved, status=200)
    set_input(d, "cloudEdit.token", good)
    res.check(d.page.eval(SCOPE + ".cloudEdit.error") == "", "typing again clears the refusal")
    press(d, "Save and Check")
    d.page.pump(0.6)
    res.check(len(bodies) == 2 and bodies[1] == {"device_id": "I-NEW", "authorization": good},
              "the new token is posted", bodies[-1:])
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("SAVED" in text and "NOT SAVED" not in text and "eyJh…c2lm" in text and "CONNECTED" in text,
              "the daemon's answer is shown at once: saved, the new token masked, connected", text[:200])
    res.check(d.page.eval(SCOPE + ".cloudEdit.token") == "" and good not in text,
              "the token box empties after the save, the token is not on the page")
    res.check(cloud_save_button(d) is True, "saved: Save and Check is off again")
    d.shot("settings_cloud_saved")
    del d.srv.post_rest["/cloud/config"]
    answer["body"] = CLOUD_OK


# GET/POST /cloud/flights as main/cloudflights.go answers them: newest first, the
# one being written marked inUse, upload false where a .noupload marker is.
CLOUD_FLIGHTS = [
    {"name": "flightlog-20261223101500.0042.sqlite", "bytes": 3 * 1024 * 1024, "modified": 1766484900,
     "upload": True, "inUse": True},
    {"name": "flightlog-20261220081000.0007.sqlite", "bytes": 12 * 1024 * 1024, "modified": 1766222000,
     "upload": False, "inUse": False},
]


def cloud_flights_backend(d):
    """A stand-in for the daemon: the list, the markers and CloudUpload_Auto."""
    state = {"flights": json.loads(json.dumps(CLOUD_FLIGHTS)), "bodies": []}
    d.srv.settings["CloudUpload_Auto"] = True

    def answer():
        return {"auto": d.srv.settings.get("CloudUpload_Auto") is not False, "flights": state["flights"]}

    def post(body):
        req = json.loads(body)
        state["bodies"].append(req)
        for f in state["flights"]:
            if f["name"] == req.get("name"):
                f["upload"] = req["upload"]
                return answer(), 200
        return {"error": "no such flight log"}, 404

    d.srv.rest["/cloud/flights"] = answer
    d.srv.post_rest["/cloud/flights"] = post
    return state


def cloud_flights_test(d, res, flights):
    """Cloud: the automatic upload switch and one upload switch per flight log."""
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("Flight Logs Upload" in text and "AUTO" in text and "2026-12-23 10:15" in text
              and "flightlog-20261220081000.0007.sqlite" in text and "NOW" in text,
              "the tab lists the flight logs, newest first, the one being written marked NOW", text[-500:])
    switches = "Array.from(document.querySelectorAll(%s)).map(e=>e.classList.contains('active'))" \
        % json.dumps(VIEW + "ui-switch[ng-model='f.upload']")
    res.check(d.page.eval(switches) == [True, False], "each switch shows its marker", d.page.eval(switches))

    d.page.eval("document.querySelectorAll(%s)[1].click()" % json.dumps(VIEW + "ui-switch[ng-model='f.upload']"))
    d.page.pump(0.6)
    res.check(flights["bodies"][-1:] == [{"name": "flightlog-20261220081000.0007.sqlite", "upload": True}],
              "switching a flight on posts its name and upload true", flights["bodies"][-1:])
    res.check(d.page.eval(switches) == [True, True], "and the daemon's answer is shown", d.page.eval(switches))

    posts = len(d.srv.posted)
    toggle(d, "cloudFlights.auto")
    d.page.pump(0.6)
    sent = [json.loads(b) for p, b in d.srv.posted[posts:] if p.startswith("/setSettings")]
    res.check(sent == [{"CloudUpload_Auto": False}], "the automatic switch posts CloudUpload_Auto", sent)
    text = d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))
    res.check("MANUAL" in text, "automatic upload off reads MANUAL", text[-500:])
    d.page.eval("document.querySelector(%s).scrollIntoView({block: 'center'})"
                % json.dumps(VIEW + ".addonSettingsCloudFlights"))
    d.page.pump(0.3)
    d.shot("settings_cloud_flights")
    toggle(d, "cloudFlights.auto")
    d.page.pump(0.6)
    res.check(d.srv.settings.get("CloudUpload_Auto") is True, "and back on")


# GET /storage/status as main/storage.go answers it: SD card, logs in RAM, a USB stick.
GB = 1024 ** 3
STORAGE_STATUS = {
    "devices": [
        {"device": "/dev/mmcblk0p2", "mount": "/", "fsType": "ext4", "kind": "sd",
         "totalBytes": 29 * GB, "freeBytes": 21 * GB, "usedBytes": 7 * GB, "holds": []},
        {"device": "tmpfs", "mount": "/var/log", "fsType": "tmpfs", "kind": "ram",
         "totalBytes": GB, "freeBytes": GB // 20, "usedBytes": GB - GB // 20,
         "holds": ["flightlogs", "logs", "recordings"]},
        {"device": "/dev/sda1", "mount": "/media/usb", "fsType": "vfat", "kind": "usb",
         "totalBytes": 64 * GB, "freeBytes": 60 * GB, "usedBytes": 4 * GB, "holds": []},
    ],
    "recordings": {"paths": ["/var/log/playback"], "files": 3, "bytes": 12 * 1024 * 1024},
    "flightLogs": {"paths": ["/var/log"], "files": 8, "bytes": 300 * 1024 * 1024,
                   "inUse": "flightlog-20261203101500.0042.sqlite"},
}


def storage_text(d):
    return d.page.eval("document.querySelector(%s).innerText" % json.dumps(VIEW + ".addonSettings"))


def storage_test(d, res):
    """Storage: free space per device, and the two delete buttons, each needing a second tap."""
    calls = []
    status = json.loads(json.dumps(STORAGE_STATUS))
    d.srv.rest["/storage/status"] = lambda: calls.append(1) or status
    res.check(not calls, "the storage status is not read until its tab is opened")
    tab(d, "Storage")
    d.page.pump(0.6)
    res.check(len(calls) == 1, "opening the tab reads the storage status", "%d calls" % len(calls))
    text = storage_text(d)
    res.check(all(m in text for m in ("/dev/mmcblk0p2", "/var/log", "/media/usb", "SD card", "RAM", "USB")),
              "one block per device, with its kind", text[:200])
    res.check("21.0 GB free" in text and "of 29.0 GB" in text, "free and total are shown per device", text[:300])
    res.check(d.page.eval("document.querySelectorAll(%s).length"
                          % json.dumps(VIEW + ".addonSettingsStorageBar .progress-bar-danger")) == 1,
              "a device 95% full has a red bar")
    res.check("3 · 12.0 MB" in text and "8 · 300 MB" in text, "files and size of recordings and flight logs", text[-800:])
    res.check("flightlog-20261203101500.0042.sqlite" in text, "the flight log being written is named as kept")
    d.shot("settings_storage")

    for folder, path, label, deleted, files in (
            ("recordings", "/storage/clean/playback", "Delete recordings", 3, 3),
            ("flightLogs", "/storage/clean/flightlogs", "Delete flight logs", 8, 8)):
        raw_before = len([p for p, _ in d.srv.posted if p.split("?")[0] == path])
        press(d, label)
        raw_after = len([p for p, _ in d.srv.posted if p.split("?")[0] == path])
        res.check(raw_after == raw_before, "the first tap on %s deletes nothing" % label)
        res.check("Tap again: delete %d files" % files in storage_text(d), "the first tap asks for a second one")
        press(d, "Cancel")
        res.check("Tap again" not in storage_text(d), "Cancel disarms the button")

        after = json.loads(json.dumps(STORAGE_STATUS))
        after[folder] = dict(after[folder], files=0, bytes=0)
        d.srv.post_rest[path] = lambda body, a=after, n=deleted: (
            {"deleted": n, "freedBytes": 5 * 1024 * 1024, "skipped": ["x"] if n == 8 else [], "errors": [], "status": a}, 200)
        press(d, label)
        press(d, "Tap again")
        d.page.pump(0.6)
        raw_after = len([p for p, _ in d.srv.posted if p.split("?")[0] == path])
        res.check(raw_after == raw_before + 1, "the second tap posts %s once" % path, "%d posts" % (raw_after - raw_before))
        text = storage_text(d)
        res.check("Deleted %d files, freed 5.0 MB" % deleted in text and "DELETED" in text,
                  "the result is reported", text[-600:])
        res.check(d.page.eval(SCOPE + ".storage.%s.files" % folder) == 0, "the folder shows empty at once")
        res.check(d.page.eval("(function(){var b=Array.from(document.querySelectorAll(%s)).find(b=>b.textContent.includes(%s));"
                              "return b ? b.disabled : null;})()" % (json.dumps(VIEW + ".addonSettings button"), json.dumps(label))) is True,
                  "an empty folder has nothing to delete")
        del d.srv.post_rest[path]
        status = after
    res.check("kept the log being written" in storage_text(d), "the kept flight log is mentioned")
    d.shot("settings_storage_cleaned")


def posted_bodies_test(d, res):
    """Every body this screen posted must be something the daemon can read."""
    bad_key, bad_type = [], []
    for body in posts(d):
        if not isinstance(body, dict):
            bad_key.append(repr(body)[:40])
            continue
        for key, value in body.items():
            want = CONF_TYPES.get(key)
            if want is None:
                bad_key.append(key)
            elif want is float:
                if isinstance(value, bool) or not isinstance(value, (int, float)):
                    bad_type.append("%s=%r" % (key, value))
            elif want is int:
                if isinstance(value, bool) or not isinstance(value, int):
                    bad_type.append("%s=%r" % (key, value))
            elif not isinstance(value, want):
                bad_type.append("%s=%r" % (key, value))
    res.check(not bad_key, "every posted key is one /setSettings knows", sorted(set(bad_key))[:4])
    res.check(not bad_type, "every posted value has the type the daemon asserts",
              sorted(set(bad_type))[:4])
    res.check(count(d) > 0, "the screen did post settings", "%d posts" % count(d))


def main():
    res = Result()
    d = Display(window="1024,768")
    # The captured /addons list is from an aircraft without this addon.
    d.srv.rest["/addons"] = d.srv.rest["/addons"] + [ADDON, MAG_ADDON]
    d.srv.rest["/devices"] = []           # devices_test takes it away and counts the 404s
    d.devices_refused = 0
    with d:
        d.page.wait("!!angular.element(document.body).injector().get('$state').get('settings')",
                    timeout=25, label="addon registered")
        d.show("addons/settings", VIEW + ".addonSettingsTabs", timeout=25)
        for section in SECTIONS:
            try:
                d.page.wait(SCOPE + ".%s !== null" % section, timeout=15, label=section)
            except TimeoutError:
                pass                      # load_test reports which one failed
        d.page.pump(0.4)

        load_test(d, res)
        for section_test in (aircraft_test, ems_test, navigation_test, check_navigation_empty, keypad_test,
                             autopilot_test, ahrs_test, knobs_test, devices_test, check_magnetometer, trim_test, offsets_test, receiver_test, hardware_test,
                             switchboard_test, audio_test, display_test, cloud_test, storage_test):
            section_test(d, res)
        posted_bodies_test(d, res)
        # The browser logs the refusals asked for: cloud_editor_test 400, trim_test 409, offsets_test 404, no more
        errors = [e for e in d.js_errors() if "status of 400" not in e and "status of 409" not in e
                  and "status of 404" not in e]
        refusals = len(d.js_errors()) - len(errors) - d.devices_refused
        res.check(not errors and refusals <= 3, "no JS errors in the whole run", d.js_errors()[:2])

    print("\n%d/%d checks passed" % (len(res.checks) - len(res.failed), len(res.checks)))
    return 1 if res.failed else 0


if __name__ == "__main__":
    sys.exit(main())

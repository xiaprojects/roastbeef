/**
 * This file is part of RB.
 *
 * Copyright (C) 2026 XIAPROJECTS SRL
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published
 * by the Free Software Foundation, version 3.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.

 * This source is part of the project RB:
 * 01 -> Display with Synthetic vision, Autopilot and ADSB
 * 02 -> Display with SixPack
 * 03 -> Display with Autopilot, ADSB, Radio, Flight Computer
 * 04 -> Display with EMS: Engine monitoring system
 * 05 -> Display with Stratux BLE Traffic
 * 06 -> Display with Android 6.25" 7" 8" 10" 10.2"
 * 07 -> Display with Stratux BLE Traffic composed by RB-05 + RB-03 in the same box
 * 08 -> Voice Recognition Box with LLM and Natural speaking and Voice Recorder
 *
 * Community edition will be free for all builders and personal use as defined by the licensing model
 * Dual licensing for commercial agreement is available
 * Please join Discord community
 *
 *
 * devicecommands.js: the pilot sends a command to an RB device on a serial port (RBP-008).
 *
 * The addresses are in main/rbcmd_rest.go, frozen in rb-platform docs/rbp-008/interfaces.md C and
 * E. No command is named here: the form is made from the catalogue of the daemon, and what a
 * device obeys is the "offer" of GET /rbcmd/targets. The daemon decides whether a command may go;
 * this page only stops a value that is outside its own limits, and asks the question the daemon
 * gives (409).
 */

angular.module('appControllers').controller('DevicecommandsCtrl', DevicecommandsCtrl);

const COMMANDS_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/rbcmd";
const COMMANDS_DEVICES_URL = URL_HOST_PROTOCOL + URL_HOST_BASE + "/devices";
const COMMANDS_POLL_MS = 1000;
const COMMANDS_TIMEOUT_MS = 5000;
const COMMANDS_BOUNCE_MS = 500;     // a finger that bounces sends one command, and does not answer the question
const COMMANDS_NUMBER_MAX = 12;     // characters, as rbcmdNumberMax of main/rbcmd_catalogue.go
const COMMANDS_LETTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZ";
const COMMANDS_DIGITS = "1234567890";

// The result of a command (interfaces.md, E). None of them says that the device did it
const COMMANDS_WORDS = {
    "sent": "Sent, waiting for the device",
    "confirmed": "The device understood it",
    "no answer": "No answer: it may or may not have acted. Look at the device.",
    "not readable": "Sent. This port cannot answer.",
    "failed": "Not sent"
};

/**
 * commandsWrong: why a value is not valid for its parameter, "" if it is. The limits between two
 * values, and the serial number, are for the daemon (422)
 * @param {Object} p - one of "params" of the catalogue
 */
function commandsWrong(p, value) {
    switch (p.type) {
        case "int":
        case "number": {
            const decimals = p.type == "number" ? (p.decimals || 0) : 0;
            if (value.length > COMMANDS_NUMBER_MAX || !/^-?[0-9]+(\.[0-9]+)?$/.test(value)) {
                return "This must be a number";
            }
            if ((value.split(".")[1] || "").length > decimals) {
                return decimals == 0 ? "This must be a whole number" : "At most " + decimals + " decimals";
            }
            return Number(value) < (p.min || 0) || Number(value) > (p.max || 0) ? "This must be " + commandsLimits(p) : "";
        }
        case "enum":
            return p.values.indexOf(value) < 0 ? "Choose a value" : "";
        case "text":
            return value.length > p.max || !new RegExp(p.pattern).test(value) ? "This is not written as the device needs it" : "";
        default: // the serial number, or the free line
            return value.trim() == "" ? "Nothing is typed" : "";
    }
}

function commandsLimits(p) {
    switch (p.type) {
        case "int":
            return "from " + (p.min || 0) + " to " + (p.max || 0);
        case "number":
            return "from " + (p.min || 0) + " to " + (p.max || 0) + ", at most " + (p.decimals || 0) + " decimals";
        case "text":
            return "at most " + p.max + " characters";
        case "serial":
            return "type the serial number of the device";
    }
    return "";
}

// The characters a value can have
function commandsKeys(p) {
    if (p.type == "int" || p.type == "number") {
        return (COMMANDS_DIGITS + (p.type == "number" && p.decimals ? "." : "") + (p.min < 0 ? "-" : "")).split("");
    }
    return (COMMANDS_LETTERS + COMMANDS_DIGITS + (p.type == "line" ? "," : "") + (p.type == "serial" ? "" : ".-=;")).split("");
}

/**
 * commandsIdentity: everything the pilot's choice rests on. When it is not the same any more, a
 * question that is open is about another device
 */
function commandsIdentity(t) {
    if (!t) {
        return "";
    }
    const d = t.device;
    return JSON.stringify([t.id, t.open, t.held, t.readBack, t.model, t.offer, d.available, d.source, d.product, d.version,
        d.serial, d.protocol, d.groups, d.image]);
}

function DevicecommandsCtrl($rootScope, $scope, $state, $http, $interval, $q) {

    const name = "devicecommands";
    console.log("Controller " + name);

    $scope.view = "devices";
    $scope.targets = [];
    $scope.models = [];
    $scope.history = [];        // the newest first
    $scope.groups = [];         // [{ name, commands: [{ key, entry }] }] of the chosen device
    $scope.target = null;
    $scope.last = null;         // its last command
    $scope.loaded = false;
    $scope.off = "";            // why there are no commands at all
    $scope.error = "";          // RB-01 does not answer
    $scope.note = { text: "", bad: false };
    $scope.form = null;         // { entry: null for a free line, key, fields: [{ param, value }] }
    $scope.typing = null;       // { field, text, keys }
    $scope.question = null;     // { line, reason, request, identity }
    $scope.busy = false;
    $scope.round = window.innerWidth == window.innerHeight && window.innerHeight <= 512;

    var catalogue = null;
    var gone = false;           // the page was left
    var asked = 0, answered = 0;
    var lastPress = -Infinity;

    const focus = $scope.keypadFocus = new KeypadFocus($scope, $state, name);

    function get(url) {
        return $http.get(url, { params: { "_": Date.now() }, timeout: COMMANDS_TIMEOUT_MS });
    }

    function say(text, bad) {
        $scope.note = { text: text, bad: bad === true };
    }

    function top() {
        const view = document.querySelector("[ui-view] .addonCommandsView");
        if (view !== null) {
            view.scrollIntoView({ behavior: "instant", block: "start" });
        }
    }

    // Each view starts at its top with no stop focused, the question on CANCEL
    $scope.go = function (view) {
        $scope.view = view;
        if (view != "ask") {
            $scope.question = null;
        }
        focus.clear();
        $scope.$$postDigest(function () {
            top();
            if (view == "ask") {
                focus.select(document.querySelector("[ui-view] .addonCommandsAsk [data-keypad-name=cancel]"));
            }
        });
    };

    $scope.back = function () {
        switch ($scope.view) {
            case "devices":
                document.location = "#/addons";
                return;
            case "commands":
                $scope.target = null;
                $scope.go("devices");
                break;
            case "text":
                $scope.go("values");
                break;
            case "ask":
                $scope.go($scope.form.fields.length > 0 ? "values" : "commands");
                say("Cancelled: nothing was sent");
                return;
            default:
                $scope.go("commands");
        }
        say("");
    };

    $scope.title = function () {
        switch ($scope.view) {
            case "values":
            case "text":
                return $scope.form.key;
            case "ask":
                return "Send this command?";
            case "history":
                return "History";
        }
        return $scope.target ? $scope.product($scope.target) : "Device commands";
    };

    function productName(product) {
        return "RB-" + (product < 10 ? "0" : "") + product;
    }

    $scope.product = function (t) {
        return t.device.available ? productName(t.device.product) : "Not available";
    };

    // What the pilot must know about a port before a command
    $scope.states = function (t) {
        const list = [];
        if (t.held) {
            list.push("A firmware install has this port");
        } else if (!t.open) {
            list.push("This port is closed");
        }
        if (t.open && !t.readBack) {
            list.push("RB-01 does not read this port: no answer will be seen");
        }
        return list;
    };

    // The product the offer was made for: of the hello, else of the model the user set
    $scope.targetProduct = function () {
        const t = $scope.target;
        if (t.device.source == "hello") {
            return t.device.product;
        }
        const model = $scope.models.find(function (m) { return m.id == t.model; });
        return model ? model.product : 0;
    };

    // One name can have two entries, for two products
    function entryOf(key) {
        const product = $scope.targetProduct();
        return catalogue.commands.find(function (e) {
            return e.since[product] > 0 && [e.name].concat(e.fixed || []).join(",") == key;
        });
    }

    function makeGroups() {
        $scope.groups = [];
        if ($scope.target === null || catalogue === null) {
            return;
        }
        $scope.target.offer.forEach(function (key) {
            const entry = entryOf(key);
            if (entry === undefined) {
                return;
            }
            var group = $scope.groups.find(function (g) { return g.name == entry.group; });
            if (group === undefined) {
                group = { name: entry.group, commands: [] };
                $scope.groups.push(group);
            }
            group.commands.push({ key: key, entry: entry });
        });
    }

    // The chosen device after an answer of the daemon. Another device, or none, ends what was begun
    function follow() {
        const before = $scope.target;
        if (before === null) {
            return;
        }
        const now = $scope.targets.find(function (t) { return t.id == before.id; }) || null;
        $scope.target = now;
        if (now === null) {
            $scope.go("devices");
            say("The port " + before.id + " is not in the settings any more. Nothing was sent.", true);
        } else if (commandsIdentity(now) != commandsIdentity(before)) {
            makeGroups();
            if (["values", "text", "ask"].indexOf($scope.view) >= 0) {
                $scope.go("commands");
                say("The device on this port changed or is gone. Nothing was sent.", true);
            }
        }
    }

    // Everything from the daemon. An answer older than one already used is dropped
    function refresh() {
        const number = ++asked;
        const devices = get(COMMANDS_DEVICES_URL).catch(function () { return { data: [] }; });
        const history = get(COMMANDS_URL + "/history").catch(function () { return { data: null }; });
        const list = catalogue !== null ? $q.when(null) : get(COMMANDS_URL + "/catalogue");
        return $q.all([get(COMMANDS_URL + "/targets"), devices, history, list]).then(function (answers) {
            if (gone || number < answered) {
                return;
            }
            answered = number;
            if (!Array.isArray(answers[0].data)) {
                return $q.reject({ status: 404 });
            }
            if (answers[3] !== null) {
                catalogue = answers[3].data;
                $scope.models = catalogue.models;
            }
            const known = Array.isArray(answers[1].data) ? answers[1].data : [];
            $scope.targets = answers[0].data;
            $scope.targets.forEach(function (t) {
                t.offer = t.offer || [];
                t.device = known.find(function (d) { return d.device == t.id; }) ||
                    { available: false, source: "none", product: 0, version: "", serial: "" };
            });
            if (Array.isArray(answers[2].data)) {
                $scope.history = answers[2].data.slice().reverse();
            }
            $scope.off = $scope.error = "";
            $scope.loaded = true;
            follow();
            $scope.last = $scope.target && $scope.history.find(function (r) { return r.target == $scope.target.id; }) || null;
        }).catch(function (answer) {
            if (gone || number < answered) {
                return;
            }
            answered = number;
            if (answer.status == 403) {
                $scope.off = reasonOf(answer);
            } else if (answer.status == 404) {
                $scope.off = "This RB-01 software cannot send commands. Update it.";
            } else {
                $scope.error = "RB-01 does not answer: this page is getting old";
                if ($scope.view == "ask") {
                    say("The question is closed: nothing was sent", true);
                    $scope.go("commands");
                }
                return;
            }
            $scope.target = null;
            say("");
            if ($scope.view != "devices") {
                $scope.go("devices");
            }
        });
    }

    $scope.choose = function (t) {
        $scope.target = t;
        $scope.last = $scope.history.find(function (r) { return r.target == t.id; }) || null;
        makeGroups();
        say("");
        $scope.go("commands");
    };

    // For a device with no hello. The setting is replaced whole, so the other ports go with it
    $scope.setModel = function (model) {
        const id = $scope.target.id;
        get(URL_SETTINGS_GET).then(function (response) {
            const devices = Object.assign({}, response.data.RBCMD_Devices);
            delete devices[id];
            if (model != "") {
                devices[id] = model;
            }
            return $http.post(URL_SETTINGS_SET, JSON.stringify({ "RBCMD_Devices": devices }), { timeout: COMMANDS_TIMEOUT_MS });
        }).then(refresh, function () {
            say("The model was not stored: RB-01 does not answer", true);
        });
    };

    $scope.limits = commandsLimits;
    $scope.wrong = function (field) {
        return commandsWrong(field.param, field.value);
    };
    $scope.ready = function () {
        return $scope.form.fields.every(function (f) { return $scope.wrong(f) == ""; });
    };
    $scope.words = function (record) {
        return (COMMANDS_WORDS[record.result] || record.result) + (record.reason ? ": " + record.reason : "");
    };

    // A command of the list: its values first, or away at once when it has none
    $scope.open = function (command) {
        $scope.form = {
            entry: command.entry, key: command.key,
            fields: (command.entry.params || []).map(function (p) { return { param: p, value: "" }; })
        };
        say("");
        if ($scope.form.fields.length == 0) {
            $scope.send();
        } else {
            $scope.go("values");
        }
    };

    $scope.openFree = function () {
        $scope.form = { entry: null, key: "Free line", fields: [{ param: { name: "Line", type: "line" }, value: "" }] };
        say("");
        $scope.go("values");
    };

    $scope.edit = function (field) {
        $scope.typing = { field: field, text: field.value, keys: commandsKeys(field.param) };
        $scope.go("text");
    };
    $scope.typed = function () {
        $scope.typing.field.value = $scope.typing.text.trim();
        $scope.go("values");
    };

    function reasonOf(answer) {
        return answer.data && answer.data.reason || "RB-01 answered " + answer.status;
    }

    function bounced() {
        const now = performance.now();
        if (now - lastPress < COMMANDS_BOUNCE_MS) {
            return true;
        }
        lastPress = now;
        return false;
    }

    $scope.send = function () {
        if ($scope.busy || !$scope.ready() || bounced()) {
            return;
        }
        const values = $scope.form.fields.map(function (f) { return f.value; });
        const request = { target: $scope.target.id };
        if ($scope.form.entry === null) {
            request.line = values[0];
        } else {
            request.name = $scope.form.entry.name;
            request.values = ($scope.form.entry.fixed || []).concat(values);
        }
        post(request, commandsIdentity($scope.target));
    };

    // The pilot said yes: once, and only if the device of the question is still there
    $scope.confirm = function () {
        if ($scope.busy || $scope.question === null || bounced()) {
            return;
        }
        const question = $scope.question;
        $scope.busy = true;
        refresh().then(function () {
            $scope.busy = false;
            if (gone || $scope.question !== question || commandsIdentity($scope.target) != question.identity) {
                return; // follow() has closed the question and said why, or the pilot has left it
            }
            $scope.go($scope.form.fields.length > 0 ? "values" : "commands");
            post(Object.assign({}, question.request, { confirmed: true }), question.identity);
        });
    };

    function post(request, identity) {
        $scope.busy = true;
        say("Sending");
        $http.post(COMMANDS_URL, JSON.stringify(request), {
            headers: { "Content-Type": "application/json" }, timeout: COMMANDS_TIMEOUT_MS
        }).then(function () {
            say(""); // the result comes with the history
        }, function (answer) {
            if (answer.status == 409 && commandsIdentity($scope.target) == identity) {
                say("");
                $scope.question = { line: answer.data.line, reason: answer.data.reason, request: request, identity: identity };
                lastPress = performance.now(); // the second half of a double press is no answer
                $scope.go("ask");
            } else if (answer.status == 409) {
                say("The device on this port changed or is gone. Nothing was sent.", true);
            } else if (answer.status > 0) {
                say(reasonOf(answer), true);
            } else {
                say("RB-01 does not answer: the command may or may not have gone. Look at the history.", true);
            }
        }).finally(function () {
            $scope.busy = false;
            if (!gone) {
                if ($scope.view != "ask" && $scope.round) {
                    top(); // the status does not stay over the keys there
                }
                refresh();
            }
        });
    }

    var polling = false;
    const timer = $interval(function () {
        if (polling) {
            return;
        }
        polling = true;
        refresh().finally(function () { polling = false; });
    }, COMMANDS_POLL_MS);
    $scope.$on("$destroy", function () {
        gone = true;
        $interval.cancel(timer);
    });
    refresh();
}

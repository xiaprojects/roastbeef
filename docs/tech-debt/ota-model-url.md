# OTA: the product model in the RB-Cloud URL

Status (2026-12-27): **built** (issue #305), not run on an RB-01. The new server must not be put
in use before the units have the new daemon: see "Order of the release".

## What changed on RB-Cloud

Packages are split by product model, and the model is a required URL segment:

| | Before | Now |
|---|---|---|
| List | `/updates/{deviceId}` | `/updates/{deviceId}/{model}` |
| Download | `/updates/{deviceId}/{file}/download` | `/updates/{deviceId}/{model}/{file}/download` |

- The JSON of the list is unchanged. A model with no packages gets `[]`.
- `{model}` is letters, digits, `-` and `_`, at most 32 characters, case-sensitive: `RB-01`.
- The old URLs answer **400** `No model field`. There is no default model.
- `Authorization=DEMO` no longer works for OTA: **401**. The unit needs its own device token.
- A package that does not exist for the model answers **404**.

## What the daemon does (`main/ota.go`)

- The model is the optional field `model` of `/boot/firmware/rb/rb-cloud.json`. Missing or empty
  means `RB-01`, so existing files keep working. The image of another product must set it: the
  daemon cannot tell which product it runs on.
- The list (`FetchAvailableUpdates`) and the download (`ApplyUpdate`) both send it.
- A model the server would not accept is refused before any request, with `invalid model` in the
  log. The value also goes into the shell command that starts the download.
- `POST /cloud/config` keeps the field, as every key it does not know.
- `GET /updates/remote?model=RB-11` lists the packages of another model, with the unit's own token.
  The OTA page (`js/ota.js`) shows them in the *RB-11 Remote Sensor Updates* section. It is a list
  only: the version running on the device is not known, and `POST /updates/install` always uses the
  unit's own model. Installing on the device is the next step
  ([usb-firmware-update.md](usb-firmware-update.md), roadmap A).

## Order of the release

The daemon itself is the `avionics` OTA package, and neither mix of versions works:

| Daemon | Server | OTA page |
|---|---|---|
| old | new | empty: the log has `API returned status: 400` |
| new | old | empty: the old server has no model URLs |

Publish the new `avionics` package and let the units install it **before** the new server is put
in use, or install it on each unit by another route. Nothing but the OTA page is affected.

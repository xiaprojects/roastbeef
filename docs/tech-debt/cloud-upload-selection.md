# Choosing which flights go to RB-Cloud

A builder asked to decide which flights are uploaded. Step 1 is built (2026-12-23); the
rest of this page is what it does not do yet.

## Step 1: one switch per flight log (built)

- A flight log `<name>.sqlite` with an empty file `<name>.sqlite.noupload` next to it is
  never uploaded. `rb_cloud_sync.py` (../rb-cloud-upload) skips it.
- `CloudUpload_Auto` (stratux.conf, default on). When it is off, `datalog.go` creates the
  marker before the log itself, so the uploader never sees the new log without its marker.
- Settings > Cloud > Flight Logs Upload has the automatic switch and one Upload switch per
  log, the log being written included (`GET/POST /cloud/flights`, main/cloudflights.go).
- The home Cloud tile reads MANUAL on orange while automatic upload is off.
- Storage > Flight Logs clean deletes the markers with their logs.

Chosen over writing 0,0 positions into the log: the file would still go up (date, engine,
attitude), the traffic and `es_messages` tables (own Mode S loopback included) still hold
positions, rows written before the flag keep real positions, and replay, last known position
and flight analysis lose the local copy.

## Not done

1. **Delete from RB-Cloud.** Switching off a log that was already uploaded only stops further
   uploads. The uploader sends the growing log about every minute, so with automatic upload on,
   part of the current flight is already on the server before the pilot switches it off.
   This needs a delete API on RB-Cloud and a call from the device.
2. **Upload only finished flights.** Skipping the log being written would close the gap above
   for pilots who decide after landing. It also stops the in-flight upload over LTE.
3. **One boot, several flights.** A log is one boot after the GPS fix, not one flight. Splitting
   at landings (ground speed, engine off) would let the pilot pick legs.
4. **Private areas.** Leave out or blur positions near home or a private strip, instead of
   the whole flight.
5. **Partial upload.** Send some tables only, for example EMS without positions, for engine
   trend monitoring without the track.
6. **Ask after landing.** A prompt on the RB-01 after shutdown or engine stop: "Upload this
   flight?".
7. **Old interface.** Only the RB-01 addon Settings have the switches; web/plates/settings.html
   does not.

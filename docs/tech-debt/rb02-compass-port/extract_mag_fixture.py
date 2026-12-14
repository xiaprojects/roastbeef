import sqlite3, json, sys, csv
src, out = sys.argv[1], sys.argv[2]
db = sqlite3.connect(src)
rows = db.execute("select GPSTime, AHRSPitch, AHRSRoll, Magnetometer, AHRSMagHeading, GPSTrueCourse, GPSGroundSpeed, AHRSTurnRate, AHRSGLoad from mySituation where Magnetometer<>'' order by rowid")
w = csv.writer(open(out, "w", newline=""), lineterminator="\n")
w.writerow(["t_utc","pitch_deg","roll_deg","mx","my","mz","rb01_heading_deg","gps_track_true_deg","gs_kt","turn_rate_dps","g_load"])
env=None
for t,p,r,m,h,trk,gs,tr,g in rows:
    d=json.loads(m)
    e=(d["MagMinX"],d["MagMaxX"],d["MagMinY"],d["MagMaxY"],d["MagMinZ"],d["MagMaxZ"],d["Offset"])
    if env is None: env=e
    assert e==env, "envelope changed"
    t=t.replace(" +0000 UTC","Z").replace(" ","T")
    f=lambda x,n=2: "" if x is None else f"{x:.{n}f}"
    w.writerow([t,f(p),f(r),f(d["X"],1),f(d["Y"],1),f(d["Z"],1),f(h),f(trk),f(gs,1),f(tr),f(g,3)])
print(env, file=sys.stderr)

# Two faults in how the flight log is written

Status (2026-12-30): **not corrected**, future work. Found while working on #282, which corrects
the stop of the log. Both were there before it. No loss of data was observed.

## 1. The list of timestamps has no lock

`dataLogTimestamps` (`main/datalog.go`) is used by three goroutines at the same time:

- `dataLog()` adds a timestamp once a second (`checkTimestamp()`),
- the GPS reader adds one for the GPS time (`setDataLogTimeWithGPS()`),
- `dataLogWriter()` reads the list and stores the database id in it (`insertData()`).

The race detector reports the first and the third; the second is from reading the code. When an
addition copies the list at the moment the writer stores an id, the id can be lost, and rows then
point to no timestamp. The moment is very short.

**Proposal:** a mutex for the list and `dataLogCurTimestamp`, held only while an entry is read,
added or changed, never during a database write.

## 2. The rows are written outside the transaction

From reading the code. `writeDataLogRows()` opens a transaction with `db.Begin()`, but
`insertData()` and `bulkInsert()` write with `db`, not with the transaction: the `database/sql`
package gives them another connection. So each `INSERT` is a transaction of its own, one per
timestamp and one or more per table, and the one that was opened stays empty. It means more
writes to the card, and a power cut can leave a part of a 10 s write in the file.

`PRAGMA synchronous=OFF` has the same limit: it is valid for the connection that ran it only.

**Proposal:** pass the transaction to both functions. To measure before and after: the time of a
write (DEBUG log) and the writes to the card, on a unit with much traffic.

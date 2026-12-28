# accepting

Package `accepting` holds a `Decider` for each OCPP version that says yes: it
accepts every station and every transaction. The tests of
[`engine`](../../engine) and the checks of [`storetest`](../../storetest) use it
to get a station to work without a CSMS.

Each type has only the methods that those tests need. Another method panics,
because the embedded interface is nil. Add the method here when a new test needs
it.

The package is internal, so no other module can import it: a `Decider` that
accepts everyone must never reach production.

[Back to ocppcore](../../README.md)

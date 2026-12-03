# MVP mode

Estimates name `default` until five usable closed project blocks, then `pace`.
Default: ceil(forecast lines / 10), clamped to 8–45 min. Project pace: aggregate
forecast lines / measured first-open-to-last-close minutes; estimate ceil(lines /
pace), minimum one minute. An open/reopened block is excluded until closed.
See [MVP guide](../../docs/mvp.md).

package main

// B1264: runtime.max_procs is optional and already defaults to the automatic
// CPU cap. There is no legacy shape to migrate, so config fix must preserve
// explicit policy files, including an omitted key and unknown runtime keys.

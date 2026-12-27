package seed

// Historical note: until the process-catalog rework this package embedded
// process_map.json (extracted from the legacy processes.html MVP) and
// seeded it into the `process_map` collection on first boot. The live
// responsibility data now comes from the company's real sheets via the
// /responsibility/*/import wizard; existing databases keep their
// `process_map` doc as a frozen read-only fallback, and fresh databases
// simply start with an empty catalog.

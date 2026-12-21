package contract

// NextServiceBootArg is the launch receipt ID argument, shared with the guest receipt checker.
const NextServiceBootArg = "modavd.services="

// A previously installed linker hook stays inert on profile-only boots.
const NextLinkerBootArg = "modavd.linker_alias=1"

package contract

// NextServiceBootArg is the launch receipt ID argument, shared with the guest receipt checker.
const NextServiceBootArg = "modavd.services="

// NextMinitouchBootArg opts this Next Play boot into relabeling the primary
// touchscreen device so adb shell (minitouch) can write to it under enforcing SELinux.
const NextMinitouchBootArg = "modavd.minitouch=1"

const NextDigitalisBootArg = "modavd.digitalis="

// A previously installed linker hook stays inert on profile-only boots.
const NextLinkerBootArg = "modavd.linker_alias=1"

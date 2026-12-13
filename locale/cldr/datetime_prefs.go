package cldr

// DateTimePrefs are preferences overriding a tag's own, as ECMA-402
// options set them on ICU4X's DateTimeFormatterPreferences.
type DateTimePrefs struct {
	// HourCycle overrides "-u-hc-" unless it is HourCycleNone.
	HourCycle HourCycle
	// Calendar overrides "-u-ca-" with a calendar algorithm or alias
	// unless it is empty or unknown.
	Calendar string
}

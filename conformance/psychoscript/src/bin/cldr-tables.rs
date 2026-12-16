//! Writes the CLDR tables IsoJS's locale code reads, from the ICU4X 2.4 compiled data psychoscript formats with.
//!
//! Usage: `cldr-tables <dir>` with `<dir>` the IsoJS `locale/cldr` package. It writes:
//!
//! - `fallback_data.go`: the likely subtags and parent locales ICU4X's `LocaleFallbacker` steps with;
//! - `decimal_data.go`: every decimal symbols entry, keyed by numbering system and data locale, and every numbering
//!   system's digits;
//! - `testdata/fallback.txt`: tags and the chain ICU4X's language-priority fallback walks for each;
//! - `testdata/decimal.txt`: the data's locales and the extra tags, numbering systems, and ICU4X's
//!   `DecimalFormatter` output for each.
//! - `collation.bin`: the collator's data and the NFD data it decomposes with, read by `collation_data.go`;
//! - `testdata/fallback_script.txt`: tags and the chain ICU4X's script-priority fallback walks for each;
//! - `testdata/collation_lookup.txt`: tags and the collation data ICU4X's `Collator` loads for each;
//! - `testdata/collation_compare.txt`: random strings, locales and options, and ICU4X's comparison of each pair.
//! - `calendar_data.go`: the lunar calendars' year tables and the regional calendar preferences;
//! - `testdata/calendar.txt`: rata dice and ICU4X's fields for each in every calendar;
//! - `testdata/calendar_resolve.txt`: tags and the calendar ICU4X's `DateTimeFormatter` resolves for each.
//! - `datetime.bin`: the date, time and glue patterns and the year, month, weekday and day period names, read by
//!   `datetime_data.go`;
//! - `testdata/datetime.txt`: tags, hour cycles, field sets and instants, and ICU4X's `DateTimeFormatter` output for
//!   each.
//!
//! It formats the Go files with `gofmt`, which must be on the path.
//!
//! The Go side ports the fallback algorithm and the formatter's symbol and digit lookups; the test data checks the
//! port against ICU4X itself.

extern crate alloc;

use std::collections::{BTreeMap, BTreeSet};
use std::fmt::Write as _;
use std::fs;
use std::path::Path;

use fixed_decimal::{Decimal, Sign};
use icu_decimal::options::{DecimalFormatterOptions, GroupingStrategy};
use icu_decimal::provider::{DecimalDigitsV1, DecimalSymbolsV1};
use icu_decimal::{DecimalFormatter, DecimalFormatterPreferences};
use icu_locale_core::Locale;
use icu_locale_fallback::provider::{LocaleLikelySubtagsLanguageV1, LocaleParentsV1};
use icu_locale_fallback::{LocaleFallbackConfig, LocaleFallbacker};
use icu_provider::prelude::*;
use icu_locale_core::subtags::{Language, Region, Script};
use icu_provider::{DataMarker, IterableDataProvider};
use zerovec::ule::AsULE;
use icu_calendar::provider::CalendarPreferredV1;
use icu_calendar::types::{LeapStatus, RataDie, YearAmbiguity, YearInfo};
use icu_calendar::{AnyCalendar, AnyCalendarKind, Date, Ref};
use icu_datetime::fieldsets::YMD;
use icu_datetime::{DateTimeFormatter, DateTimeFormatterPreferences};
use icu_locale_core::preferences::extensions::unicode::keywords::{CalendarAlgorithm, HijriCalendarAlgorithm};

/// The paths the baked data macros name.
mod icu {
    pub mod collator {
        pub use icu_collator::*;
    }
    pub mod collections {
        pub use icu_collections::*;
    }
    pub mod decimal {
        pub use icu_decimal::*;
    }
    pub mod datetime {
        pub use icu_datetime::*;
    }
}

/// A provider over the decimal data that can also list its identifiers.
struct Decimals;
const _: () = {
    use icu_decimal_data::*;
    make_provider!(Decimals);
    impl_decimal_symbols_v1!(Decimals, ITER);
    impl_decimal_digits_v1!(Decimals, ITER);
};

/// The numbering systems the decimal test data asks for besides each locale's own; `wxyz` has no data.
const TEST_SYSTEMS: &[&str] = &["", "latn", "arab", "thai", "wxyz"];

/// Tags the test data adds to the ones the data names: scripts, variants, subdivisions and regions the data has no
/// entry for, and languages it doesn't know.
const EXTRA_TAGS: &[&str] = &[
    "und", "xx", "xx-EG", "en-US", "en-GB", "en-IN", "en-AU", "en-150", "en-001", "en-Latn-US", "en-Cyrl",
    "en-Arab-IN", "en-US-posix", "en-fonipa", "en-US-fonipa", "en-u-sd-gbsct", "en-US-u-sd-usca", "en-u-rg-gbzzzz",
    "ar-EG", "ar-AE", "ar-MA", "ar-Latn", "ar-Arab-EG", "ar-001", "de-CH", "de-AT", "de-LI", "es-419", "es-MX",
    "es-US", "es-AR", "fr-CA", "fr-CH", "pt-BR", "pt-PT", "pt-AO", "zh", "zh-Hans", "zh-Hant", "zh-TW", "zh-HK",
    "zh-MO", "zh-Hant-HK", "zh-Hans-HK", "zh-SG", "sr", "sr-Latn", "sr-Cyrl", "sr-ME", "sr-Latn-ME", "bs-Cyrl",
    "uz-Arab", "uz-Cyrl", "pa-Arab", "pa-PK", "ks-Deva", "ff-Adlm", "ff-Latn-SN", "az-Arab", "ms-Arab", "mn-Mong",
    "hi-Latn", "ca-ES-valencia", "be-tarask", "nb", "no", "nn", "iw", "in", "ji", "tl", "mo", "sh", "fa-AF", "ur-IN",
    "bn-IN", "ta-LK", "ta-MY", "ne-IN", "my", "th-TH", "ja-JP", "ko-KR", "he-IL", "el-CY", "tr-CY", "ru-UA", "kk-Arab",
];

fn main() {
    let dir = std::env::args().nth(1).expect("usage: cldr-tables <locale/cldr dir>");
    let dir = Path::new(&dir);
    fs::create_dir_all(dir.join("testdata")).expect("create testdata");

    let symbol_ids = IterableDataProvider::<DecimalSymbolsV1>::iter_ids(&Decimals).expect("decimal symbol ids");
    let digit_ids = IterableDataProvider::<DecimalDigitsV1>::iter_ids(&Decimals).expect("decimal digit ids");

    let tags = test_tags(&symbol_ids);
    let mut data_tags: BTreeSet<String> = symbol_ids.iter().map(|id| id.locale.to_string()).collect();
    data_tags.extend(EXTRA_TAGS.iter().map(|t| t.to_string()));
    let data_tags: Vec<String> = data_tags.into_iter().collect();
    fs::write(dir.join("fallback_data.go"), fallback_go()).expect("write fallback_data.go");
    fs::write(dir.join("decimal_data.go"), decimal_go(&symbol_ids, &digit_ids)).expect("write decimal_data.go");
    fs::write(dir.join("testdata/fallback.txt"), fallback_test(&tags)).expect("write fallback.txt");
    fs::write(dir.join("testdata/decimal.txt"), decimal_test(&data_tags)).expect("write decimal.txt");
    let mut script_tags: BTreeSet<String> = tags.iter().cloned().collect();
    script_tags.extend(collation_tags());
    let script_tags: Vec<String> = script_tags.into_iter().collect();
    fs::write(dir.join("testdata/fallback_script.txt"), fallback_script_test(&script_tags)).expect("write fallback_script.txt");
    fs::write(dir.join("collation.bin"), collation_blob()).expect("write collation.bin");
    fs::write(dir.join("testdata/collation_lookup.txt"), collation_lookup_test(&collation_tags())).expect("write collation_lookup.txt");
    fs::write(dir.join("testdata/collation_compare.txt"), collation_compare_test()).expect("write collation_compare.txt");
    fs::write(dir.join("calendar_data.go"), calendar_go()).expect("write calendar_data.go");
    fs::write(dir.join("testdata/calendar.txt"), calendar_test()).expect("write calendar.txt");
    fs::write(dir.join("testdata/calendar_resolve.txt"), calendar_resolve_test(&tags)).expect("write calendar_resolve.txt");
    fs::write(dir.join("datetime.bin"), datetime_blob()).expect("write datetime.bin");
    fs::write(dir.join("testdata/datetime.txt"), datetime_test(&tags)).expect("write datetime.txt");
    fs::write(dir.join("timezone.bin"), timezone_blob()).expect("write timezone.bin");
    fs::write(dir.join("testdata/timezone.txt"), timezone_test(&tags)).expect("write timezone.txt");
    fs::write(dir.join("testdata/timezone_iana.txt"), timezone_iana_test()).expect("write timezone_iana.txt");

    // Format the Go files as the repository keeps them.
    let status = std::process::Command::new("gofmt")
        .arg("-w")
        .arg(dir.join("fallback_data.go"))
        .arg(dir.join("decimal_data.go"))
        .arg(dir.join("calendar_data.go"))
        .status()
        .expect("run gofmt");
    assert!(status.success(), "gofmt failed");
}

/// The tags the test data covers: every locale the decimal and parent data name, every likely subtags key, and the
/// extra tags.
fn test_tags(symbol_ids: &BTreeSet<DataIdentifierCow<'static>>) -> Vec<String> {
    let mut tags = BTreeSet::new();
    for id in symbol_ids {
        tags.insert(id.locale.to_string());
    }
    let parents = load_singleton::<LocaleParentsV1>();
    for (child, parent) in parents.get().parents.iter() {
        tags.insert(String::from_utf8_lossy(child.as_bytes()).into_owned());
        let (l, s, r): (Language, Option<Script>, Option<Region>) = un(parent);
        tags.insert(join(l.as_str(), s.as_ref().map(|s| s.as_str()), r.as_ref().map(|r| r.as_str())));
    }
    let likely = load_singleton::<LocaleLikelySubtagsLanguageV1>();
    let likely = likely.get();
    for (lang, sr) in likely.language.iter() {
        let (s, r): (Script, Region) = un(sr);
        let lang = lang.try_into_tinystr().expect("language");
        tags.insert(lang.to_string());
        tags.insert(format!("{lang}-{}", r.as_str()));
        tags.insert(format!("{lang}-{}", s.as_str()));
    }
    for (lr, _) in likely.language_region.iter() {
        let (l, r) = (lr.0, lr.1);
        tags.insert(format!("{}-{}", l.try_into_tinystr().expect("language"), r.try_into_tinystr().expect("region")));
    }
    for (ls, _) in likely.language_script.iter() {
        let (l, s) = (ls.0, ls.1);
        tags.insert(format!("{}-{}", l.try_into_tinystr().expect("language"), s.try_into_tinystr().expect("script")));
    }
    tags.extend(EXTRA_TAGS.iter().map(|t| t.to_string()));
    tags.into_iter().filter(|t| t.parse::<Locale>().is_ok()).collect()
}

/// Reads a value stored unaligned in a ZeroMap.
fn un<T: AsULE>(u: &T::ULE) -> T {
    T::from_unaligned(*u)
}

fn load_singleton<M: DataMarker>() -> DataPayload<M>
where
    icu_locale_fallback::provider::Baked: DataProvider<M>,
{
    DataProvider::<M>::load(&icu_locale_fallback::provider::Baked, Default::default()).expect("singleton").payload
}

fn join(lang: &str, script: Option<&str>, region: Option<&str>) -> String {
    let mut out = lang.to_owned();
    for part in [script, region].into_iter().flatten() {
        out.push('-');
        out.push_str(part);
    }
    out
}

/// A Go string literal for `s`.
fn quote(s: &str) -> String {
    let mut out = String::from("\"");
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            ' '..='~' => out.push(c),
            _ => out.push_str(&escape(c)),
        }
    }
    out.push('"');
    out
}

/// The Go escape of `c`: `\u` and four hex digits, or `\U` and eight above the basic plane.
fn escape(c: char) -> String {
    if (c as u32) > 0xFFFF { format!("\\U{:08x}", c as u32) } else { format!("\\u{:04x}", c as u32) }
}

fn header() -> String {
    "// Code generated by conformance/psychoscript/src/bin/cldr-tables.rs from ICU4X 2.4's compiled data; DO NOT EDIT.\n\npackage cldr\n\nimport \"github.com/aperturerobotics/isojs/internal/table\"\n\n"
        .to_owned()
}

/// The likely subtags and parent locales, as Go tables sorted by key.
fn fallback_go() -> String {
    let likely = load_singleton::<LocaleLikelySubtagsLanguageV1>();
    let likely = likely.get();
    let mut out = header();

    let mut language = BTreeMap::new();
    for (lang, sr) in likely.language.iter() {
        let (s, _r): (Script, Region) = un(sr);
        language.insert(lang.try_into_tinystr().expect("language").to_string(), s.as_str().to_owned());
    }
    out.push_str("// likelyScript maps a language to its likely script.\nvar likelyScript = []table.Entry[string, string]{\n");
    for (k, v) in &language {
        writeln!(out, "\t{{Key: {}, Val: {}}},", quote(k), quote(v)).unwrap_or(());
    }
    out.push_str("}\n\n");

    let mut region = BTreeMap::new();
    for (lr, s) in likely.language_region.iter() {
        let (l, r) = (lr.0, lr.1);
        let s: Script = un(s);
        region.insert(
            format!("{}-{}", l.try_into_tinystr().expect("language"), r.try_into_tinystr().expect("region")),
            s.as_str().to_owned(),
        );
    }
    out.push_str(
        "// likelyRegionScript maps a language and region, joined by a hyphen, to their likely script where it isn't\n// the language's own.\nvar likelyRegionScript = []table.Entry[string, string]{\n",
    );
    for (k, v) in &region {
        writeln!(out, "\t{{Key: {}, Val: {}}},", quote(k), quote(v)).unwrap_or(());
    }
    out.push_str("}\n\n");

    let parents = load_singleton::<LocaleParentsV1>();
    out.push_str("// parents maps a locale to its explicit parent, where it isn't the one the algorithm derives.\nvar parents = []table.Entry[string, Locale]{\n");
    for (child, parent) in parents.get().parents.iter() {
        let (l, s, r): (Language, Option<Script>, Option<Region>) = un(parent);
        writeln!(
            out,
            "\t{{Key: {}, Val: Locale{{Language: {}, Script: {}, Region: {}}}}},",
            quote(&String::from_utf8_lossy(child.as_bytes())),
            quote(l.as_str()),
            quote(s.as_ref().map_or("", |s| s.as_str())),
            quote(r.as_ref().map_or("", |r| r.as_str())),
        )
        .unwrap_or(());
    }
    out.push_str("}\n");
    out
}

/// Every decimal symbols entry and every numbering system's digits, as Go tables.
fn decimal_go(
    symbol_ids: &BTreeSet<DataIdentifierCow<'static>>,
    digit_ids: &BTreeSet<DataIdentifierCow<'static>>,
) -> String {
    let mut out = header();
    let mut unique: Vec<String> = Vec::new();
    let mut keys = BTreeMap::new();
    for id in symbol_ids {
        let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
        let payload = DataProvider::<DecimalSymbolsV1>::load(&Decimals, req).expect("symbols").payload;
        let s = payload.get();
        let g = &s.grouping_sizes;
        let lit = format!(
            "{{MinusPrefix: {}, MinusSuffix: {}, PlusPrefix: {}, PlusSuffix: {}, Decimal: {}, Group: {}, System: {}, Primary: {}, Secondary: {}, MinGrouping: {}}}",
            quote(s.strings.minus_sign_prefix()),
            quote(s.strings.minus_sign_suffix()),
            quote(s.strings.plus_sign_prefix()),
            quote(s.strings.plus_sign_suffix()),
            quote(s.strings.decimal_separator()),
            quote(s.strings.grouping_separator()),
            quote(s.strings.numsys()),
            g.primary,
            g.secondary,
            g.min_grouping,
        );
        let at = unique.iter().position(|u| *u == lit).unwrap_or_else(|| {
            unique.push(lit);
            unique.len() - 1
        });
        let key = format!("{}/{}", id.marker_attributes.as_str(), id.locale);
        assert!(id.locale.variant.is_none(), "decimal data keyed by a variant: {key}");
        keys.insert(key, at);
    }
    out.push_str("// decimalSymbols are the distinct decimal symbols entries.\nvar decimalSymbols = [...]DecimalSymbols{\n");
    for u in &unique {
        writeln!(out, "\t{u},").unwrap_or(());
    }
    out.push_str("}\n\n");
    out.push_str(
        "// decimalSymbolsIndex maps a numbering system (empty for the locale's own) and a data locale, joined by a slash,\n// to their entry in decimalSymbols.\nvar decimalSymbolsIndex = []table.Entry[string, uint8]{\n",
    );
    for (k, v) in &keys {
        writeln!(out, "\t{{Key: {}, Val: {v}}},", quote(k)).unwrap_or(());
    }
    out.push_str("}\n\n");

    out.push_str("// decimalDigits maps a numbering system to its digits zero to nine.\nvar decimalDigits = []table.Entry[string, [10]rune]{\n");
    for id in digit_ids {
        let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
        let digits = DataProvider::<DecimalDigitsV1>::load(&Decimals, req).expect("digits").payload;
        let list: Vec<String> = digits.get().iter().map(|c| format!("'{}'", escape(*c))).collect();
        writeln!(out, "\t{{Key: {}, Val: [10]rune{{{}}}}},", quote(id.marker_attributes.as_str()), list.join(", ")).unwrap_or(());
    }
    out.push_str("}\n");
    out
}

/// Each tag and the locales ICU4X's language-priority fallback steps through from it, up to and including `und`.
fn fallback_test(tags: &[String]) -> String {
    let fallbacker = LocaleFallbacker::new().for_config(LocaleFallbackConfig::default());
    let mut out = String::new();
    for tag in tags {
        let locale: Locale = tag.parse().expect("tag");
        let prefs = icu_locale_core::preferences::LocalePreferences::from(&locale);
        let mut it = fallbacker.fallback_for(prefs.to_data_locale_language_priority());
        let mut chain = Vec::new();
        loop {
            chain.push(it.get().to_string());
            if it.get().is_unknown() {
                break;
            }
            it.step();
        }
        writeln!(out, "{tag}\t{}", chain.join(" ")).unwrap_or(());
    }
    out
}

/// Each tag and numbering system with ICU4X's formatting of -1234567.5, +1234, 1000 under the auto, min2 and always
/// grouping strategies, and 10000, tab separated.
fn decimal_test(tags: &[String]) -> String {
    let mut out = String::new();
    for tag in tags {
        for nu in TEST_SYSTEMS {
            let full = if nu.is_empty() { tag.clone() } else { format!("{tag}-u-nu-{nu}") };
            let Ok(locale) = full.parse::<Locale>() else { continue };
            let prefs = DecimalFormatterPreferences::from(&locale);
            let format = |strategy: GroupingStrategy, d: &Decimal| {
                let f = DecimalFormatter::try_new(prefs, DecimalFormatterOptions::from(strategy)).expect("formatter");
                f.format(d).to_string()
            };
            let neg: Decimal = "-1234567.5".parse().expect("decimal");
            let plus = Decimal::from(1234).with_sign(Sign::Positive);
            let mut fields = vec![tag.clone(), nu.to_string(), format(GroupingStrategy::Auto, &neg), format(GroupingStrategy::Auto, &plus)];
            for g in [GroupingStrategy::Auto, GroupingStrategy::Min2, GroupingStrategy::Always] {
                fields.push(format(g, &Decimal::from(1000)));
            }
            fields.push(format(GroupingStrategy::Auto, &Decimal::from(10000)));
            writeln!(out, "{}", fields.join("\t")).unwrap_or(());
        }
    }
    out
}

// ---------- collation ----------

/// A provider over the collation data that can also list its identifiers.
struct Collations;
const _: () = {
    use icu_collator_data::*;
    make_provider!(Collations);
    impl_collation_tailoring_v1!(Collations, ITER);
    impl_collation_diacritics_v1!(Collations, ITER);
    impl_collation_metadata_v1!(Collations, ITER);
    impl_collation_reordering_v1!(Collations, ITER);
};

/// The collation types a `-u-co-` keyword names, which select collation data by marker attribute.
const COLLATION_TYPES: &[&str] = &[
    "compat", "dict", "ducet", "emoji", "eor", "phonebk", "phonetic", "pinyin", "search", "searchjl", "standard",
    "stroke", "trad", "unihan", "zhuyin",
];

/// Tags the collation tests compare under: tailored languages and scripts, collation types and keywords, and
/// locales that reach their data only by script fallback.
const COLLATION_TAGS: &[&str] = &[
    "und", "en", "en-US", "en-US-posix", "es", "es-u-co-trad", "de", "de-u-co-phonebk", "de-AT", "da", "da-u-kf-false",
    "nb", "sv", "sv-u-co-search", "fi", "cs", "sk", "pl", "hr", "sr", "sr-Latn", "sr-Latn-ME", "bs-Cyrl", "lt", "lv",
    "tr", "az", "vi", "ee", "yo", "fr", "fr-CA", "ja", "ja-u-co-unihan", "ko", "ko-u-co-searchjl", "zh",
    "zh-Hant", "zh-TW", "zh-HK", "zh-u-co-stroke", "zh-u-co-zhuyin", "zh-u-co-pinyin", "yue", "th", "lo", "my",
    "km", "hi", "bn", "si", "ar", "ur", "fa", "he", "ru", "uk", "el", "ka", "hy", "am", "bo", "dz", "kk-Arab",
    "und-Cyrl", "xx-Cyrl", "xx", "en-u-kn", "en-u-kn-false", "en-u-kf-upper", "en-u-kf-lower", "en-u-co-emoji",
    "en-u-co-eor", "haw", "ln", "to", "wo", "ff-Adlm", "pa-Arab", "mn-Mong", "uz-Cyrl", "cy", "mt",
];

/// The text pieces the random comparison strings are made of, as UTF-16 code units: Latin with case, diacritics and
/// contraction letters, digits, punctuation, scripts with tailorings, Hangul and jamo, Thai, Tibetan, kana and Han
/// with supplementary characters, combining marks including those the collator expands, controls, noncharacters,
/// private use, unassigned and the lone surrogates.
fn atoms() -> Vec<Vec<u16>> {
    let text = [
        "a", "b", "c", "d", "h", "i", "l", "n", "o", "s", "z", "A", "B", "C", "H", "I", "L", "Z", "0", "1", "2", "9",
        "10", "007", " ", "-", "_", ".", "'", "!", "@", "$", "%", "\u{a0}", "\t", "á", "à", "â", "ä", "ã", "å", "ç",
        "é", "è", "ê", "ë", "ñ", "ö", "ø", "ß", "æ", "œ", "ł", "ő", "ş", "ğ", "ı", "İ", "ǆ", "ǅ", "Ǆ", "ơ", "ư", "ạ",
        "ố", "ẫ", "Ä", "Ö", "Ñ", "Æ", "Ø", "\u{300}", "\u{301}", "\u{302}", "\u{308}", "\u{327}", "\u{323}",
        "\u{307}", "\u{340}", "\u{341}", "\u{343}", "\u{344}", "\u{34f}", "\u{345}", "\u{1ab0}", "\u{20d0}", "ch",
        "Ch", "ll", "aa", "rr", "dz", "ij", "ae", "oe", "ss", "th", "cs", "ly", "gy", "가", "각", "힣", "\u{1100}",
        "\u{1161}", "\u{11a8}", "\u{3131}", "ก", "เ", "ไ", "ำ", "\u{e31}", "\u{e48}", "ๆ", "ເ", "ກ", "か", "が", "ゕ",
        "カ", "ｶ", "ー", "ゝ", "ゞ", "ㇰ", "中", "文", "字", "一", "丁", "兀", "\u{20000}", "\u{2a6a5}", "々", "\u{f71}",
        "\u{f72}", "\u{f73}", "\u{f75}", "\u{f81}", "\u{f80}", "\u{fb2}", "\u{f40}", "а", "й", "ё", "Ё", "я", "ѐ",
        "α", "ά", "ΐ", "Ω", "ϊ", "ა", "ա", "ا", "ب", "ٱ", "\u{64b}", "ש", "\u{5b4}", "क", "\u{94d}", "ष", "\u{93c}",
        "ड़", "ক", "\u{9cd}", "ක", "\u{dca}", "က", "\u{103a}", "ក", "\u{17d2}", "😀", "👍", "\u{1f3fd}", "€", "¥",
        "©", "™", "٣", "０", "²", "½", "Ⅻ", "①", "\u{0}", "\u{1}", "\u{fffd}", "\u{fffe}", "\u{ffff}", "\u{e000}",
        "\u{378}", "\u{e0001}", "\u{10ffff}", "\u{200d}", "\u{ad}", "i\u{307}", "I\u{307}", "Ì", "ĩ", "ǰ", "ẞ", "ﬁ",
        "Å", "\u{212b}", "\u{1e9b}\u{323}", "\u{fdfa}", "ᄀ", "\u{1d15e}", "\u{2f800}", "ꙮ",
    ];
    let mut out: Vec<Vec<u16>> = text.iter().map(|s| s.encode_utf16().collect()).collect();
    out.extend([vec![0xD800], vec![0xDC00], vec![0xDBFF, 0x61]]);
    out
}

/// A splitmix64 generator, so the test data is the same on every run.
struct Rand(u64);

impl Rand {
    fn next(&mut self) -> u64 {
        self.0 = self.0.wrapping_add(0x9E37_79B9_7F4A_7C15);
        let mut z = self.0;
        z = (z ^ (z >> 30)).wrapping_mul(0xBF58_476D_1CE4_E5B9);
        z = (z ^ (z >> 27)).wrapping_mul(0x94D0_49BB_1331_11EB);
        z ^ (z >> 31)
    }

    fn below(&mut self, n: usize) -> usize {
        (self.next() % n as u64) as usize
    }
}

/// A little-endian writer for the collation blob.
struct Blob(Vec<u8>);

impl Blob {
    fn u8(&mut self, v: u8) {
        self.0.push(v);
    }
    fn u16(&mut self, v: u16) {
        self.0.extend_from_slice(&v.to_le_bytes());
    }
    fn u32(&mut self, v: u32) {
        self.0.extend_from_slice(&v.to_le_bytes());
    }
    fn u64(&mut self, v: u64) {
        self.0.extend_from_slice(&v.to_le_bytes());
    }
    fn len(&mut self, n: usize) {
        self.u32(u32::try_from(n).expect("length"));
    }
    fn u16s(&mut self, v: impl ExactSizeIterator<Item = u16>) {
        self.len(v.len());
        v.for_each(|x| self.u16(x));
    }
    fn u32s(&mut self, v: impl ExactSizeIterator<Item = u32>) {
        self.len(v.len());
        v.for_each(|x| self.u32(x));
    }
    fn u64s(&mut self, v: impl ExactSizeIterator<Item = u64>) {
        self.len(v.len());
        v.for_each(|x| self.u64(x));
    }
    fn str(&mut self, s: &str) {
        self.len(s.len());
        self.0.extend_from_slice(s.as_bytes());
    }

    /// A CodePointTrie of u32 values: its header, then its index and data arrays.
    fn trie(&mut self, t: &icu_collections::codepointtrie::CodePointTrie<'_, u32>) {
        let v = serde_json::to_value(t).expect("serialize trie");
        let h = &v["header"];
        let n = |k: &str| h[k].as_u64().unwrap_or_else(|| panic!("trie header {k}"));
        self.u32(n("high_start") as u32);
        self.u16(n("shifted12_high_start") as u16);
        self.u16(n("index3_null_offset") as u16);
        self.u32(n("data_null_offset") as u32);
        self.u32(n("null_value") as u32);
        let kind = match &h["trie_type"] {
            serde_json::Value::String(s) if s == "Fast" => 0,
            serde_json::Value::String(s) if s == "Small" => 1,
            serde_json::Value::Number(x) => x.as_u64().expect("trie type") as u8,
            other => panic!("trie type {other}"),
        };
        self.u8(kind);
        let nums = |k: &str| -> Vec<u64> {
            v[k].as_array().unwrap_or_else(|| panic!("trie {k}")).iter().map(|x| x.as_u64().expect("trie value")).collect()
        };
        let index = nums("index");
        self.u16s(index.iter().map(|&x| x as u16));
        let data = nums("data");
        self.u32s(data.iter().map(|&x| x as u32));
    }

    /// A CollationData: its trie, CEs, CE32s and contexts.
    fn collation_data(&mut self, d: &icu_collator::provider::CollationData<'_>) {
        self.trie(&d.trie);
        self.u64s(d.ces.iter());
        self.u32s(d.ce32s.iter());
        self.u16s(d.contexts.iter());
    }
}

/// The collation blob: the NFD data, the jamo CE32s, the special primaries, the root, then the tailorings,
/// diacritics tables and reorderings each written once, and for each of the metadata, tailoring, diacritics and
/// reordering markers the `attribute/locale` keys it has data for with the metadata bits or the table's index.
fn collation_blob() -> Vec<u8> {
    use icu_collator::provider::*;
    use icu_normalizer::provider::{NormalizerNfdDataV1, NormalizerNfdTablesV1};
    let mut b = Blob(Vec::new());
    b.0.extend_from_slice(b"ICU4XCOLLATION24");

    let nfd = DataProvider::<NormalizerNfdDataV1>::load(&icu_normalizer::provider::Baked, Default::default()).expect("nfd").payload;
    let tables = DataProvider::<NormalizerNfdTablesV1>::load(&icu_normalizer::provider::Baked, Default::default()).expect("nfd tables").payload;
    b.trie(&nfd.get().trie);
    b.u16(nfd.get().passthrough_cap);
    b.u16s(tables.get().scalars16.iter());
    b.u32s(tables.get().scalars24.iter().map(u32::from));

    let jamo = DataProvider::<CollationJamoV1>::load(&Baked, Default::default()).expect("jamo").payload;
    b.u32s(jamo.get().ce32s.iter());
    let special = DataProvider::<CollationSpecialPrimariesV1>::load(&Baked, Default::default()).expect("special").payload;
    b.u16s(special.get().last_primaries.iter());
    b.u8(special.get().numeric_primary);
    b.u16s(special.get().compressible_bytes.iter());
    let root = DataProvider::<CollationRootV1>::load(&Baked, Default::default()).expect("root").payload;
    b.collation_data(root.get());

    // Write each distinct table once and key the identifiers to it.
    fn tables_of<M, F>(b: &mut Blob, write: F) -> Vec<(String, u32)>
    where
        M: DataMarker,
        Collations: DataProvider<M> + IterableDataProvider<M>,
        F: Fn(&mut Blob, &<M::DataStruct as icu_provider::prelude::yoke::Yokeable<'_>>::Output),
    {
        let mut seen: BTreeMap<Vec<u8>, u32> = BTreeMap::new();
        let mut body = Blob(Vec::new());
        let mut keys = Vec::new();
        for id in IterableDataProvider::<M>::iter_ids(&Collations).expect("ids") {
            let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
            let payload = DataProvider::<M>::load(&Collations, req).expect("load").payload;
            let mut one = Blob(Vec::new());
            write(&mut one, payload.get());
            let n = seen.len() as u32;
            let idx = *seen.entry(one.0.clone()).or_insert_with(|| {
                body.0.extend_from_slice(&one.0);
                n
            });
            keys.push((format!("{}/{}", id.marker_attributes.as_str(), id.locale), idx));
        }
        b.len(seen.len());
        b.0.extend_from_slice(&body.0);
        keys
    }
    let tailoring = tables_of::<CollationTailoringV1, _>(&mut b, |b, d| b.collation_data(d));
    let diacritics = tables_of::<CollationDiacriticsV1, _>(&mut b, |b, d| b.u16s(d.secondaries.iter()));
    let reordering = tables_of::<CollationReorderingV1, _>(&mut b, |b, d| {
        b.u32(d.min_high_no_reorder);
        b.0.extend(d.reorder_table.iter());
        b.u32s(d.reorder_ranges.iter());
    });
    let mut metadata = Vec::new();
    for id in IterableDataProvider::<CollationMetadataV1>::iter_ids(&Collations).expect("ids") {
        let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
        let bits = DataProvider::<CollationMetadataV1>::load(&Collations, req).expect("load").payload.get().bits;
        metadata.push((format!("{}/{}", id.marker_attributes.as_str(), id.locale), bits));
    }
    for keys in [metadata, tailoring, diacritics, reordering] {
        b.len(keys.len());
        for (k, v) in keys {
            b.str(&k);
            b.u32(v);
        }
    }
    b.0
}

/// Each tag and the locales ICU4X's script-priority fallback, which collation data uses, steps through from it.
fn fallback_script_test(tags: &[String]) -> String {
    let mut config = LocaleFallbackConfig::default();
    config.priority = icu_locale_fallback::LocaleFallbackPriority::Script;
    let fallbacker = LocaleFallbacker::new().for_config(config);
    let mut out = String::new();
    for tag in tags {
        let locale: Locale = tag.parse().expect("tag");
        let prefs = icu_locale_core::preferences::LocalePreferences::from(&locale);
        let mut it = fallbacker.fallback_for(icu_collator::provider::CollationTailoringV1::make_locale(prefs));
        let mut chain = Vec::new();
        loop {
            chain.push(it.get().to_string());
            if it.get().is_unknown() {
                break;
            }
            it.step();
        }
        writeln!(out, "{tag}\t{}", chain.join(" ")).unwrap_or(());
    }
    out
}

/// Each tag, with and without each collation type, and the data the collator loads for it as its
/// LocaleSpecificDataHolder does: the metadata bits and the `attribute/locale` keys of the metadata, tailoring,
/// diacritics and reordering it read, `-` for data it skips.
fn collation_lookup_test(tags: &[String]) -> String {
    use icu_collator::provider::*;
    let mut out = String::new();
    for tag in tags {
        for co in std::iter::once("").chain(COLLATION_TYPES.iter().copied()) {
            let full = if co.is_empty() { tag.clone() } else { format!("{tag}-u-co-{co}") };
            let Ok(locale) = full.parse::<Locale>() else { continue };
            let prefs = icu_collator::CollatorPreferences::from(&locale);
            let attr = prefs.collation_type.as_ref().map(|c| c.as_str().to_owned()).unwrap_or_default();
            let data_locale = CollationTailoringV1::make_locale(prefs.locale_preferences);
            let attrs = DataMarkerAttributes::from_str_or_panic(&attr);
            let req = DataRequest {
                id: DataIdentifierBorrowed::for_marker_attributes_and_locale(attrs, &data_locale),
                ..Default::default()
            };
            let fallback_req = DataRequest {
                id: DataIdentifierBorrowed::for_marker_attributes_and_locale(Default::default(), &data_locale),
                ..Default::default()
            };
            // The response names the locale it fell back to, or none for the requested one.
            fn found<M: DataMarker>(
                attr: &str,
                at: &DataLocale,
                r: Result<DataResponse<M>, DataError>,
                fb: impl FnOnce() -> Result<DataResponse<M>, DataError>,
            ) -> (DataPayload<M>, String) {
                let name = |l: Option<DataLocale>| l.unwrap_or_else(|| at.clone()).to_string();
                match r {
                    Ok(r) => (r.payload, format!("{attr}/{}", name(r.metadata.locale))),
                    Err(_) => {
                        let r = fb().expect("fallback load");
                        (r.payload, format!("/{}", name(r.metadata.locale)))
                    }
                }
            }
            let (meta, meta_key) = found::<CollationMetadataV1>(&attr, &data_locale, Collations.load(req), || Collations.load(fallback_req));
            let bits = meta.get().bits;
            let tail_key = if bits & (1 << 3) != 0 {
                found::<CollationTailoringV1>(&attr, &data_locale, Collations.load(req), || Collations.load(fallback_req)).1
            } else {
                "-".to_owned()
            };
            let reord_key = if bits & (1 << 5) != 0 {
                found::<CollationReorderingV1>(&attr, &data_locale, Collations.load(req), || Collations.load(fallback_req)).1
            } else {
                "-".to_owned()
            };
            // Tailored diacritics load without the fallback to no attribute, so a collation type the locale's
            // diacritics lack fails the collator.
            let dia_key = if bits & (1 << 4) != 0 {
                let r: Result<DataResponse<CollationDiacriticsV1>, _> = Collations.load(req);
                match r {
                    Ok(r) => format!("{attr}/{}", r.metadata.locale.unwrap_or_else(|| data_locale.clone())),
                    Err(_) => "error".to_owned(),
                }
            } else {
                "-".to_owned()
            };
            writeln!(out, "{full}\t{bits}\t{meta_key}\t{tail_key}\t{dia_key}\t{reord_key}").unwrap_or(());
        }
    }
    out
}

/// Random comparisons and ICU4X's results: the tag, the options (strength `p`, `s`, `t`, `q` or `i`, case level `0`
/// or `1`, alternate handling `n` or `s`, max variable `0` to `3`, each `-` when unset), the two strings as
/// dot-separated hex UTF-16 code units, and the order, tab separated. The second string is often an edit of the
/// first, so comparisons reach the later levels.
fn collation_compare_test() -> String {
    use icu_collator::options::{AlternateHandling, CaseLevel, CollatorOptions, MaxVariable, Strength};
    let atoms = atoms();
    let nfd = icu_normalizer::DecomposingNormalizerBorrowed::new_nfd();
    let nfc = icu_normalizer::ComposingNormalizerBorrowed::new_nfc();
    let mut rng = Rand(0x1505_2024);
    let mut out = String::new();
    let mut collators = BTreeMap::new();
    for _ in 0..12000 {
        let tag = COLLATION_TAGS[rng.below(COLLATION_TAGS.len())];
        let mut opts = CollatorOptions::default();
        let mut code = String::new();
        match rng.below(8) {
            0 => code.push('-'),
            1 => {
                opts.strength = Some(Strength::Primary);
                code.push('p')
            }
            2 => {
                opts.strength = Some(Strength::Secondary);
                code.push('s')
            }
            3 | 4 => {
                opts.strength = Some(Strength::Tertiary);
                code.push('t')
            }
            5 | 6 => {
                opts.strength = Some(Strength::Quaternary);
                code.push('q')
            }
            _ => {
                opts.strength = Some(Strength::Identical);
                code.push('i')
            }
        }
        match rng.below(3) {
            0 => code.push('-'),
            1 => {
                opts.case_level = Some(CaseLevel::Off);
                code.push('0')
            }
            _ => {
                opts.case_level = Some(CaseLevel::On);
                code.push('1')
            }
        }
        match rng.below(3) {
            0 => code.push('-'),
            1 => {
                opts.alternate_handling = Some(AlternateHandling::NonIgnorable);
                code.push('n')
            }
            _ => {
                opts.alternate_handling = Some(AlternateHandling::Shifted);
                code.push('s')
            }
        }
        match rng.below(6) {
            0..=1 => code.push('-'),
            n => {
                opts.max_variable = Some([MaxVariable::Space, MaxVariable::Punctuation, MaxVariable::Symbol, MaxVariable::Currency][n - 2]);
                code.push(char::from(b'0' + (n - 2) as u8))
            }
        }
        let collator = collators.entry((tag, code.clone())).or_insert_with(|| {
            let locale: Locale = tag.parse().expect("tag");
            icu_collator::Collator::try_new(icu_collator::CollatorPreferences::from(&locale), opts).expect("collator")
        });

        // Build a string, then an edit of it or another string.
        let make = |rng: &mut Rand| {
            let n = rng.below(7);
            (0..n).map(|_| atoms[rng.below(atoms.len())].clone()).collect::<Vec<_>>()
        };
        let a = make(&mut rng);
        let mut b = a.clone();
        let flat = |v: &[Vec<u16>]| v.concat();
        let b = match rng.below(9) {
            0 | 1 => flat(&make(&mut rng)),
            2 if !b.is_empty() => {
                let i = rng.below(b.len());
                b[i] = atoms[rng.below(atoms.len())].clone();
                flat(&b)
            }
            3 => {
                let i = rng.below(b.len() + 1);
                b.insert(i, atoms[rng.below(atoms.len())].clone());
                flat(&b)
            }
            4 if !b.is_empty() => {
                b.remove(rng.below(b.len()));
                flat(&b)
            }
            5 => flat(&b).iter().map(|&u| if (0x61..=0x7A).contains(&u) { u - 32 } else if (0x41..=0x5A).contains(&u) { u + 32 } else { u }).collect(),
            6 => nfd.normalize_utf16(&flat(&b)).into_owned(),
            7 => nfc.normalize_utf16(&flat(&b)).into_owned(),
            _ => flat(&b),
        };
        let a = flat(&a);
        let order = match collator.compare_utf16(&a, &b) {
            std::cmp::Ordering::Less => -1,
            std::cmp::Ordering::Equal => 0,
            std::cmp::Ordering::Greater => 1,
        };
        let hex = |v: &[u16]| v.iter().map(|u| format!("{u:x}")).collect::<Vec<_>>().join(".");
        writeln!(out, "{tag}\t{code}\t{}\t{}\t{order}", hex(&a), hex(&b)).unwrap_or(());
    }
    out
}

/// The tags the collation lookup test covers: every locale the collation metadata names, and the comparison tags.
fn collation_tags() -> Vec<String> {
    let mut tags: BTreeSet<String> = IterableDataProvider::<icu_collator::provider::CollationMetadataV1>::iter_ids(&Collations)
        .expect("ids")
        .iter()
        .map(|id| id.locale.to_string())
        .collect();
    tags.extend(COLLATION_TAGS.iter().map(|t| t.to_string()));
    tags.into_iter().filter(|t| t.parse::<Locale>().is_ok()).collect()
}

/// The calendars the Go port converts to, by the calendar names the Go side uses.
const CALENDARS: &[(&str, AnyCalendarKind)] = &[
    ("buddhist", AnyCalendarKind::Buddhist),
    ("chinese", AnyCalendarKind::Chinese),
    ("coptic", AnyCalendarKind::Coptic),
    ("dangi", AnyCalendarKind::Dangi),
    ("ethiopic", AnyCalendarKind::Ethiopian),
    ("ethioaa", AnyCalendarKind::EthiopianAmeteAlem),
    ("gregory", AnyCalendarKind::Gregorian),
    ("hebrew", AnyCalendarKind::Hebrew),
    ("indian", AnyCalendarKind::Indian),
    ("islamic-civil", AnyCalendarKind::HijriTabularTypeIIFriday),
    ("islamic-tbla", AnyCalendarKind::HijriTabularTypeIIThursday),
    ("islamic-umalqura", AnyCalendarKind::HijriUmmAlQura),
    ("iso8601", AnyCalendarKind::Iso),
    ("japanese", AnyCalendarKind::Japanese),
    ("persian", AnyCalendarKind::Persian),
    ("roc", AnyCalendarKind::Roc),
];

/// The Go name of a calendar kind.
fn calendar_name(kind: AnyCalendarKind) -> &'static str {
    CALENDARS.iter().find(|(_, k)| *k == kind).map_or("unknown", |(n, _)| n)
}

/// The rata die of an ISO date.
fn iso_rd(y: i32, m: u8, d: u8) -> i64 {
    Date::try_new_iso(y, m, d).expect("iso date").to_rata_die().to_i64_date()
}

/// The years of a lunar calendar ICU4X reads from tables, from `first` to `last`: each year's new year as a rata die,
/// its month lengths as bits by ordinal (set for 30 days), and the ordinal of its leap month, 0 for none. The dates
/// are scanned from the rata dice `from` up to `to`, which must cover the years.
fn lunar_years(kind: AnyCalendarKind, first: i32, last: i32, from: i64, to: i64) -> Vec<(i64, u16, u8)> {
    let cal = AnyCalendar::new(kind);
    let mut years: BTreeMap<i32, (i64, u16, u8)> = BTreeMap::new();
    for rd in from..to {
        let d = Date::from_rata_die(RataDie::new(rd), Ref(&cal));
        if d.day_of_month().0 != 1 {
            continue;
        }
        let year = match d.year() {
            YearInfo::Era(e) => e.extended_year,
            YearInfo::Cyclic(c) => c.related_iso,
            _ => unreachable!("unknown year kind"),
        };
        let m = d.month();
        let entry = years.entry(year).or_insert((0, 0, 0));
        if m.ordinal == 1 {
            entry.0 = rd;
        }
        if d.days_in_month() == 30 {
            entry.1 |= 1 << (m.ordinal - 1);
        }
        if m.leap_status() == LeapStatus::Leap {
            entry.2 = m.ordinal;
        }
    }
    (first..=last)
        .map(|y| {
            let v = years[&y];
            assert!(v.0 != 0, "year {y} of {kind:?} not covered");
            v
        })
        .collect()
}

/// The table range of the Chinese and Korean calendars, both of which use the Qing table before 1912, and of the
/// Umm al-Qura calendar.
const LUNISOLAR_FIRST: i32 = 1900;
const LUNISOLAR_LAST: i32 = 2102;
const UMM_AL_QURA_FIRST: i32 = 1300;
const UMM_AL_QURA_LAST: i32 = 1600;

/// The BCP 47 name of a calendar algorithm.
fn algorithm_name(a: CalendarAlgorithm) -> &'static str {
    use CalendarAlgorithm::*;
    match a {
        Buddhist => "buddhist",
        Chinese => "chinese",
        Coptic => "coptic",
        Dangi => "dangi",
        Ethioaa => "ethioaa",
        Ethiopic => "ethiopic",
        Gregory => "gregory",
        Hebrew => "hebrew",
        Indian => "indian",
        Hijri(Some(HijriCalendarAlgorithm::Umalqura)) => "islamic-umalqura",
        Hijri(Some(HijriCalendarAlgorithm::Tbla)) => "islamic-tbla",
        Hijri(Some(HijriCalendarAlgorithm::Civil)) => "islamic-civil",
        Hijri(Some(HijriCalendarAlgorithm::Rgsa)) => "islamic-rgsa",
        Hijri(_) => "islamic",
        Iso8601 => "iso8601",
        Japanese => "japanese",
        Persian => "persian",
        Roc => "roc",
        _ => "unknown",
    }
}

/// The calendar preference of a data locale, as its default and Hijri calendar names.
fn calendar_preference(locale: &str) -> (&'static str, &'static str) {
    let locale: DataLocale = locale.parse().expect("data locale");
    let pref = DataProvider::<CalendarPreferredV1>::load(
        &icu_calendar::provider::Baked,
        DataRequest { id: DataIdentifierBorrowed::for_locale(&locale), metadata: Default::default() },
    )
    .expect("calendar preference")
    .payload;
    let pref = pref.get();
    (algorithm_name(pref.default_algorithm), algorithm_name(CalendarAlgorithm::Hijri(Some(pref.default_hijri_algorithm))))
}

/// The calendar tables, as Go: the lunar years ICU4X reads from tables, each region's calendar preference where it
/// isn't the root's, and the likely region of each language and language and script whose likely region has one.
fn calendar_go() -> String {
    let mut out = header();

    // The table-driven lunar years.
    let lunisolar = (iso_rd(LUNISOLAR_FIRST - 1, 12, 1), iso_rd(LUNISOLAR_LAST + 1, 3, 1));
    let umm_al_qura = (iso_rd(1882, 10, 1), iso_rd(2175, 1, 1));
    for (name, kind, first, last, (from, to)) in [
        ("chinaYears", AnyCalendarKind::Chinese, LUNISOLAR_FIRST, LUNISOLAR_LAST, lunisolar),
        ("koreaYears", AnyCalendarKind::Dangi, LUNISOLAR_FIRST, LUNISOLAR_LAST, lunisolar),
        ("ummAlQuraYears", AnyCalendarKind::HijriUmmAlQura, UMM_AL_QURA_FIRST, UMM_AL_QURA_LAST, umm_al_qura),
    ] {
        writeln!(out, "// {name} are the {kind:?} calendar's years from {first} to {last}.\nvar {name} = [...]lunarYear{{").unwrap_or(());
        for (ny, months, leap) in lunar_years(kind, first, last, from, to) {
            writeln!(out, "\t{{{ny}, 0x{months:04x}, {leap}}},").unwrap_or(());
        }
        out.push_str("}\n\n");
    }
    writeln!(
        out,
        "const (\n\tlunisolarFirstYear = {LUNISOLAR_FIRST}\n\tummAlQuraFirstYear = {UMM_AL_QURA_FIRST}\n)\n"
    )
    .unwrap_or(());

    // The regional preferences that differ from the root's.
    let root = calendar_preference("und");
    let mut regions = BTreeMap::new();
    for a in b'A'..=b'Z' {
        for b in b'A'..=b'Z' {
            let region = format!("{}{}", a as char, b as char);
            let pref = calendar_preference(&format!("und-{region}"));
            if pref != root {
                regions.insert(region, pref);
            }
        }
    }
    writeln!(
        out,
        "// rootCalendar and rootHijriCalendar are the calendar preference of a region without its own.\nconst (\n\trootCalendar = {}\n\trootHijriCalendar = {}\n)\n",
        quote(root.0),
        quote(root.1)
    )
    .unwrap_or(());
    out.push_str("// regionCalendars maps a region to its preferred calendar and Hijri calendar.\nvar regionCalendars = []table.Entry[string, [2]string]{\n");
    for (region, (cal, hijri)) in &regions {
        writeln!(out, "\t{{Key: {}, Val: [2]string{{{}, {}}}}},", quote(region), quote(cal), quote(hijri)).unwrap_or(());
    }
    out.push_str("}\n\n");

    // The likely regions that lead to a regional preference.
    let likely = load_singleton::<LocaleLikelySubtagsLanguageV1>();
    let likely = likely.get();
    let mut language_region = BTreeMap::new();
    for (lang, sr) in likely.language.iter() {
        let (_s, r): (Script, Region) = un(sr);
        language_region.insert(lang.try_into_tinystr().expect("language").to_string(), r.as_str().to_owned());
    }
    let mut keyed = BTreeMap::new();
    for (lang, region) in &language_region {
        if regions.contains_key(region) {
            keyed.insert(lang.clone(), region.clone());
        }
    }
    for (ls, r) in likely.language_script.iter() {
        let lang = ls.0.try_into_tinystr().expect("language").to_string();
        let script = ls.1.try_into_tinystr().expect("script").to_string();
        let r: Region = un(r);
        let own = language_region.get(&lang).is_some_and(|l| regions.contains_key(l));
        if regions.contains_key(r.as_str()) || own {
            keyed.insert(format!("{lang}-{script}"), r.as_str().to_owned());
        }
    }
    out.push_str(
        "// likelyCalendarRegions maps a language, or a language and script joined by a hyphen, to its likely region,\n// where either has a calendar preference; the language and script entry wins.\nvar likelyCalendarRegions = []table.Entry[string, string]{\n",
    );
    for (k, v) in &keyed {
        writeln!(out, "\t{{Key: {}, Val: {}}},", quote(k), quote(v)).unwrap_or(());
    }
    out.push_str("}\n");
    out
}

/// One date's fields in a calendar, as the calendar test data writes them: the year as `era:<code>:<index>:<year>:
/// <extended>:<ambiguity>` or `cyclic:<year>:<related iso>`, the month as `<ordinal>:<number>:<N|L|B>`, then the day
/// of the month, the day of the year and the ISO weekday.
fn calendar_row(cal: &AnyCalendar, rd: i64) -> String {
    let d = Date::from_rata_die(RataDie::new(rd), Ref(cal));
    let year = match d.year() {
        YearInfo::Era(e) => {
            let ambiguity = match e.ambiguity {
                YearAmbiguity::Unambiguous => 0,
                YearAmbiguity::CenturyRequired => 1,
                YearAmbiguity::EraRequired => 2,
                YearAmbiguity::EraAndCenturyRequired => 3,
            };
            format!("era:{}:{}:{}:{}:{ambiguity}", e.era, e.era_index.map_or(-1, i32::from), e.year, e.extended_year)
        }
        YearInfo::Cyclic(c) => format!("cyclic:{}:{}", c.year, c.related_iso),
        _ => "unknown".to_owned(),
    };
    let m = d.month();
    let leap = match m.leap_status() {
        LeapStatus::Normal => 'N',
        LeapStatus::Leap => 'L',
        LeapStatus::Base => 'B',
        _ => '?',
    };
    format!(
        "{rd}\t{year}\t{}:{}:{leap}\t{}\t{}\t{}",
        m.ordinal,
        m.number(),
        d.day_of_month().0,
        d.day_of_year().0,
        d.weekday() as u8
    )
}

/// Each calendar's fields for rata dice across JavaScript's date range, around 1800 to 2200, and through the days the
/// calendars change rules: the lunar tables' ends, the Japanese eras' starts and the range's ends.
fn calendar_test() -> String {
    // The JavaScript range, a day past each end for local time.
    let epoch = iso_rd(1970, 1, 1);
    let (js_min, js_max) = (epoch - 100_000_001, epoch + 100_000_001);
    let (modern_min, modern_max) = (iso_rd(1800, 1, 1), iso_rd(2200, 1, 1));
    let mut rng = Rand(0xCA1E_DA25);
    let mut out = String::new();
    for &(name, kind) in CALENDARS {
        let cal = AnyCalendar::new(kind);
        let mut rds = BTreeSet::new();
        rds.extend([js_min, js_max, epoch, 0, 1, -1, iso_rd(1, 1, 1), iso_rd(0, 12, 31)]);
        for _ in 0..400 {
            rds.insert(js_min + rng.below((js_max - js_min) as usize) as i64);
            rds.insert(modern_min + rng.below((modern_max - modern_min) as usize) as i64);
        }
        // Every day for 45 days either side of the years the rules change at, and every fifth day around them.
        let around = |rds: &mut BTreeSet<i64>, rd: i64| {
            rds.extend(rd - 45..rd + 45);
            rds.extend((rd - 800..rd + 800).step_by(5));
        };
        // The first days of years where eras and ambiguities change, and the days around the epochs.
        for y in [-1, 0, 1, 2, 999, 1000, 1949, 1950, 2049, 2050] {
            rds.extend([iso_rd(y, 1, 1) - 1, iso_rd(y, 1, 1)]);
        }
        for (y, m, d) in [(622, 7, 16), (622, 7, 19), (284, 8, 29), (622, 3, 22), (-3760, 9, 7), (-3760, 10, 7)] {
            rds.extend(iso_rd(y, m, d) - 12..iso_rd(y, m, d) + 12);
        }
        match kind {
            AnyCalendarKind::Chinese | AnyCalendarKind::Dangi => {
                for y in [LUNISOLAR_FIRST - 1, LUNISOLAR_FIRST, 1911, 1912, LUNISOLAR_LAST, LUNISOLAR_LAST + 1] {
                    around(&mut rds, iso_rd(y, 2, 1));
                }
                // The first and last day of every month the mean approximation computes near the tables.
                for range in [iso_rd(1800, 1, 1)..iso_rd(LUNISOLAR_FIRST, 3, 1), iso_rd(LUNISOLAR_LAST, 1, 1)..iso_rd(2250, 1, 1)] {
                    for rd in range.filter(|&rd| Date::from_rata_die(RataDie::new(rd), Ref(&cal)).day_of_month().0 == 1) {
                        rds.extend([rd - 1, rd]);
                    }
                }
            }
            AnyCalendarKind::Persian => {
                // The new years where the 33 year rule needs correcting, and the years around them.
                for y in 2120..3612 {
                    rds.extend([iso_rd(y, 3, 20), iso_rd(y, 3, 21)]);
                }
            }
            AnyCalendarKind::HijriUmmAlQura => {
                around(&mut rds, iso_rd(1882, 11, 12));
                around(&mut rds, iso_rd(2174, 10, 1));
            }
            AnyCalendarKind::Japanese => {
                for (y, m, d) in [(1868, 10, 23), (1873, 1, 1), (1912, 7, 30), (1926, 12, 25), (1989, 1, 8), (2019, 5, 1)] {
                    rds.extend(iso_rd(y, m, d) - 3..iso_rd(y, m, d) + 3);
                }
            }
            _ => {}
        }
        for rd in rds {
            writeln!(out, "{name}\t{}", calendar_row(&cal, rd)).unwrap_or(());
        }
    }
    out
}

/// The calendar requests the resolution test data tries with every tag: none, each named calendar, the ones that
/// resolve by region, and an unknown one.
const CALENDAR_REQUESTS: &[&str] = &[
    "", "islamic", "islamic-rgsa", "iso8601", "gregory", "japanese", "buddhist", "chinese", "coptic", "dangi",
    "ethioaa", "ethiopic", "hebrew", "indian", "islamic-civil", "islamic-tbla", "islamic-umalqura", "persian", "roc",
    "bogus", "islamicc", "ethiopic-amete-alem",
];

/// Each tag, with a `-u-ca-` request when one is given, and the calendar ICU4X's `DateTimeFormatter` resolves for
/// it: every request with a few tags, and no request or `islamic` with every likely subtags key and the extras.
fn calendar_resolve_test(tags: &[String]) -> String {
    let resolve = |tag: &str| -> String {
        let locale: Locale = tag.parse().expect("tag");
        let prefs = DateTimeFormatterPreferences::from(&locale);
        match DateTimeFormatter::try_new(prefs, YMD::medium()) {
            Ok(f) => calendar_name(f.calendar().kind()).to_owned(),
            Err(e) => format!("error {e:?}"),
        }
    };
    let with = |tag: &str, ca: &str| -> String {
        if ca.is_empty() {
            tag.to_owned()
        } else if tag.contains("-u-") {
            format!("{tag}-ca-{ca}")
        } else {
            format!("{tag}-u-ca-{ca}")
        }
    };
    let mut out = String::new();
    let mut seen = BTreeSet::new();
    let mut emit = |tag: String, out: &mut String| {
        if seen.insert(tag.clone()) && tag.parse::<Locale>().is_ok() {
            writeln!(out, "{tag}\t{}", resolve(&tag)).unwrap_or(());
        }
    };
    for base in ["und", "en", "en-US", "fa", "fa-IR", "th", "ar", "ar-SA", "ar-EG", "ja", "zh", "en-u-rg-sazzzz"] {
        for ca in CALENDAR_REQUESTS {
            emit(with(base, ca), &mut out);
        }
    }
    let extra = [
        "en-u-rg-thzzzz", "th-u-rg-uszzzz", "en-TH", "en-u-sd-thbk", "fa-Latn", "uz-Arab", "az-Arab", "ps", "ps-PK",
        "ar-AE", "ar-BH", "ar-KW", "ar-QA", "ar-IR", "und-IR", "und-Arab", "und-Thai", "ku-Arab", "ckb", "lrc", "mzn",
        "en-u-rg-ir", "en-u-rg-irzzzz", "en-IR-u-rg-uszzzz", "fa-x-u-ca-gregory",
    ];
    for tag in tags.iter().map(String::as_str).chain(extra) {
        for ca in ["", "islamic"] {
            emit(with(tag, ca), &mut out);
        }
    }
    let likely = load_singleton::<LocaleLikelySubtagsLanguageV1>();
    for (ls, _) in likely.get().language_script.iter() {
        let lang = ls.0.try_into_tinystr().expect("language").to_string();
        let script = ls.1.try_into_tinystr().expect("script").to_string();
        emit(format!("{lang}-{script}"), &mut out);
    }
    out
}

/// A provider over the datetime data that can also list its identifiers.
struct Datetimes;
const _: () = {
    use icu_datetime_data::*;
    make_provider!(Datetimes);
    impl_datetime_patterns_date_buddhist_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_chinese_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_coptic_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_dangi_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_ethiopian_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_gregorian_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_hebrew_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_indian_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_hijri_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_japanese_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_persian_v1!(Datetimes, ITER);
    impl_datetime_patterns_date_roc_v1!(Datetimes, ITER);
    impl_datetime_patterns_time_v1!(Datetimes, ITER);
    impl_datetime_patterns_glue_v1!(Datetimes, ITER);
    impl_datetime_names_year_buddhist_v1!(Datetimes, ITER);
    impl_datetime_names_year_chinese_v1!(Datetimes, ITER);
    impl_datetime_names_year_coptic_v1!(Datetimes, ITER);
    impl_datetime_names_year_dangi_v1!(Datetimes, ITER);
    impl_datetime_names_year_ethiopian_v1!(Datetimes, ITER);
    impl_datetime_names_year_gregorian_v1!(Datetimes, ITER);
    impl_datetime_names_year_hebrew_v1!(Datetimes, ITER);
    impl_datetime_names_year_indian_v1!(Datetimes, ITER);
    impl_datetime_names_year_hijri_v1!(Datetimes, ITER);
    impl_datetime_names_year_japanese_v1!(Datetimes, ITER);
    impl_datetime_names_year_persian_v1!(Datetimes, ITER);
    impl_datetime_names_year_roc_v1!(Datetimes, ITER);
    impl_datetime_names_month_buddhist_v1!(Datetimes, ITER);
    impl_datetime_names_month_chinese_v1!(Datetimes, ITER);
    impl_datetime_names_month_coptic_v1!(Datetimes, ITER);
    impl_datetime_names_month_dangi_v1!(Datetimes, ITER);
    impl_datetime_names_month_ethiopian_v1!(Datetimes, ITER);
    impl_datetime_names_month_gregorian_v1!(Datetimes, ITER);
    impl_datetime_names_month_hebrew_v1!(Datetimes, ITER);
    impl_datetime_names_month_indian_v1!(Datetimes, ITER);
    impl_datetime_names_month_hijri_v1!(Datetimes, ITER);
    impl_datetime_names_month_japanese_v1!(Datetimes, ITER);
    impl_datetime_names_month_persian_v1!(Datetimes, ITER);
    impl_datetime_names_month_roc_v1!(Datetimes, ITER);
    impl_datetime_names_weekday_v1!(Datetimes, ITER);
    impl_datetime_names_dayperiod_v1!(Datetimes, ITER);
    impl_timezone_names_essentials_v1!(Datetimes, ITER);
    impl_timezone_names_locations_override_v1!(Datetimes, ITER);
    impl_timezone_names_locations_root_v1!(Datetimes, ITER);
    impl_timezone_names_generic_long_v1!(Datetimes, ITER);
    impl_timezone_names_generic_short_v1!(Datetimes, ITER);
    impl_timezone_names_standard_long_v1!(Datetimes, ITER);
    impl_timezone_names_specific_long_v1!(Datetimes, ITER);
    impl_timezone_names_specific_short_v1!(Datetimes, ITER);
};

/// Writes each distinct table of marker `M` once, preceded by their count, and returns the `attribute/locale` keys
/// with the index of their table.
fn datetime_tables<M, F>(b: &mut Blob, write: F) -> Vec<(String, u32)>
where
    M: DataMarker,
    Datetimes: DataProvider<M> + IterableDataProvider<M>,
    F: Fn(&mut Blob, &<M::DataStruct as icu_provider::prelude::yoke::Yokeable<'_>>::Output),
{
    let mut seen: BTreeMap<Vec<u8>, u32> = BTreeMap::new();
    let mut body = Blob(Vec::new());
    let mut keys = Vec::new();
    for id in IterableDataProvider::<M>::iter_ids(&Datetimes).expect("ids") {
        let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
        let payload = DataProvider::<M>::load(&Datetimes, req).expect("load").payload;
        let mut one = Blob(Vec::new());
        write(&mut one, payload.get());
        let n = seen.len() as u32;
        let idx = *seen.entry(one.0.clone()).or_insert_with(|| {
            body.0.extend_from_slice(&one.0);
            n
        });
        keys.push((format!("{}/{}", id.marker_attributes.as_str(), id.locale), idx));
    }
    b.len(seen.len());
    b.0.extend_from_slice(&body.0);
    keys
}

/// Writes a key table: its count, then each key and table index.
fn datetime_keys(b: &mut Blob, keys: Vec<(String, u32)>) {
    b.len(keys.len());
    for (k, v) in keys {
        b.str(&k);
        b.u32(v);
    }
}

/// A field length's index: 1 to 6 for its letter count, 17 plus the override for a numeric override.
fn field_length_idx(l: icu_datetime::provider::fields::FieldLength) -> u8 {
    use icu_datetime::provider::fields::FieldLength::*;
    match l {
        One => 1,
        Two => 2,
        Three => 3,
        Four => 4,
        Five => 5,
        Six => 6,
        NumericOverride(o) => 17 + o as u8,
    }
}

/// A pattern's items as bytes: a field is 0x01, its symbol letter and its length index; a fractional second is 0x02,
/// its digit count and its length index; a literal is its UTF-8.
fn pattern_bytes(items: impl Iterator<Item = icu_datetime::provider::pattern::PatternItem>) -> Vec<u8> {
    use icu_datetime::provider::fields::FieldSymbol;
    use icu_datetime::provider::pattern::PatternItem;
    let mut out = Vec::new();
    for item in items {
        match item {
            PatternItem::Field(f) => {
                if let FieldSymbol::DecimalSecond(ds) = f.symbol {
                    out.extend([2, ds as u8, field_length_idx(f.length)]);
                } else {
                    let c = char::from(f.symbol);
                    assert!(c.is_ascii(), "field letter {c}");
                    out.extend([1, c as u8, field_length_idx(f.length)]);
                }
            }
            PatternItem::Literal(c) => {
                assert!(c > '\u{2}', "literal {c:?}");
                let mut buf = [0; 4];
                out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
            }
        }
    }
    out
}

/// A pattern's metadata byte, its time granularity: 0 none, 1 hours, 2 minutes, 3 seconds, 4 nanoseconds.
fn pattern_metadata(p: &icu_datetime::provider::pattern::runtime::Pattern<'_>) -> u8 {
    let d = format!("{:?}", p.metadata);
    d.trim_start_matches("PatternMetadata(").trim_end_matches(')').parse().unwrap_or_else(|_| panic!("metadata {d}"))
}

/// A packed patterns table: the standard, variant 0 and variant 1 patterns, each at the long, medium and short lengths,
/// as their metadata byte and items; a missing variant repeats the standard patterns.
fn packed_patterns(b: &mut Blob, d: &icu_datetime::provider::packed_pattern::PackedPatterns<'_>) {
    let builder = d.to_builder();
    let standard = &builder.standard;
    for variant in [Some(standard), builder.variant0.as_ref(), builder.variant1.as_ref()] {
        let v = variant.unwrap_or(standard);
        for p in [&v.long, &v.medium, &v.short] {
            let p = p.other();
            b.u8(pattern_metadata(p));
            let items = pattern_bytes(p.items.iter());
            b.len(items.len());
            b.0.extend_from_slice(&items);
        }
    }
}

/// A single placeholder pattern as text with U+0001 where the placeholder goes; a few leap month patterns have none.
fn single_placeholder(p: &icu_pattern::SinglePlaceholderPattern) -> String {
    use writeable::Writeable;
    let s = p.interpolate(["\u{1}"]).write_to_string().into_owned();
    assert!(s.matches('\u{1}').count() <= 1, "placeholders in {s:?}");
    s
}

/// Year names: 0 and the names by era index for fixed eras, 1 and the names by cyclic year for cyclic years.
fn year_names(b: &mut Blob, d: &icu_datetime::provider::names::YearNames<'_>) {
    use icu_datetime::provider::names::YearNames;
    #[allow(unreachable_patterns)]
    let (kind, names) = match d {
        YearNames::FixedEras(v) => (0, v),
        YearNames::Cyclic(v) => (1, v),
        _ => panic!("year names {d:?}"),
    };
    b.u8(kind);
    b.len(names.len());
    names.iter().for_each(|s| b.str(s));
}

/// Month names: 0 and the names for linear names; 1 and the leap pattern for leap numeric; 2 and the leap and base
/// offsets and patterns for leap numeric with base; 3 for numeric; 4 and the names with the leap and base patterns last
/// for leap patterns.
fn month_names(b: &mut Blob, d: &icu_datetime::provider::names::MonthNames<'_>) {
    use icu_datetime::provider::names::MonthNames;
    #[allow(unreachable_patterns)]
    match d {
        MonthNames::Linear(v) => {
            b.u8(0);
            b.len(v.len());
            v.iter().for_each(|s| b.str(s));
        }
        MonthNames::LeapNumeric(p) => {
            b.u8(1);
            b.str(&single_placeholder(p));
        }
        MonthNames::LeapNumericWithBase(v) => {
            b.u8(2);
            b.len(v.len());
            for t in v.iter() {
                b.u8(t.sized as u8);
                b.str(&single_placeholder(&t.variable));
            }
        }
        MonthNames::Numeric => b.u8(3),
        MonthNames::LeapPattern(v) => {
            b.u8(4);
            b.len(v.len());
            let n = v.len();
            for (i, s) in v.iter().enumerate() {
                if i + 2 >= n {
                    let p = icu_pattern::SinglePlaceholderPattern::from_ref_store(s).expect("leap pattern");
                    b.str(&single_placeholder(p));
                } else {
                    b.str(s);
                }
            }
        }
        _ => panic!("month names {d:?}"),
    }
}

/// A list of names.
fn names_list(b: &mut Blob, v: &zerovec::VarZeroVec<'_, str>) {
    b.len(v.len());
    v.iter().for_each(|s| b.str(s));
}

/// The datetime blob: the magic, then for each calendar's date patterns, the time patterns, the glue patterns, each
/// calendar's year names, each calendar's month names, the weekday names and the day period names, the distinct tables
/// and their `attribute/locale` keys. Calendars are in the order of `DATETIME_CALENDARS`.
fn datetime_blob() -> Vec<u8> {
    use icu_datetime::provider::names::*;
    use icu_datetime::provider::semantic_skeletons::*;
    let mut b = Blob(Vec::new());
    b.0.extend_from_slice(b"ICU4XDATETIME24\0");
    macro_rules! section {
        ($m:ty, $f:expr) => {{
            let keys = datetime_tables::<$m, _>(&mut b, $f);
            datetime_keys(&mut b, keys);
        }};
    }
    macro_rules! dates {
        ($($m:ty),*) => {$(section!($m, |b, d| packed_patterns(b, d));)*};
    }
    dates!(
        DatetimePatternsDateBuddhistV1, DatetimePatternsDateChineseV1, DatetimePatternsDateCopticV1,
        DatetimePatternsDateDangiV1, DatetimePatternsDateEthiopianV1, DatetimePatternsDateGregorianV1,
        DatetimePatternsDateHebrewV1, DatetimePatternsDateIndianV1, DatetimePatternsDateHijriV1,
        DatetimePatternsDateJapaneseV1, DatetimePatternsDatePersianV1, DatetimePatternsDateRocV1
    );
    section!(DatetimePatternsTimeV1, |b, d| packed_patterns(b, d));
    section!(DatetimePatternsGlueV1, |b, d| {
        use icu_datetime::provider::pattern::GenericPatternItem;
        let mut out = Vec::new();
        for item in d.pattern.items.iter() {
            match item {
                GenericPatternItem::Placeholder(n) => out.extend([1, n]),
                GenericPatternItem::Literal(c) => {
                    assert!(c > '\u{1}', "glue literal {c:?}");
                    let mut buf = [0; 4];
                    out.extend_from_slice(c.encode_utf8(&mut buf).as_bytes());
                }
            }
        }
        b.len(out.len());
        b.0.extend_from_slice(&out);
    });
    macro_rules! years {
        ($($m:ty),*) => {$(section!($m, |b, d| year_names(b, d));)*};
    }
    years!(
        DatetimeNamesYearBuddhistV1, DatetimeNamesYearChineseV1, DatetimeNamesYearCopticV1, DatetimeNamesYearDangiV1,
        DatetimeNamesYearEthiopianV1, DatetimeNamesYearGregorianV1, DatetimeNamesYearHebrewV1, DatetimeNamesYearIndianV1,
        DatetimeNamesYearHijriV1, DatetimeNamesYearJapaneseV1, DatetimeNamesYearPersianV1, DatetimeNamesYearRocV1
    );
    macro_rules! months {
        ($($m:ty),*) => {$(section!($m, |b, d| month_names(b, d));)*};
    }
    months!(
        DatetimeNamesMonthBuddhistV1, DatetimeNamesMonthChineseV1, DatetimeNamesMonthCopticV1, DatetimeNamesMonthDangiV1,
        DatetimeNamesMonthEthiopianV1, DatetimeNamesMonthGregorianV1, DatetimeNamesMonthHebrewV1,
        DatetimeNamesMonthIndianV1, DatetimeNamesMonthHijriV1, DatetimeNamesMonthJapaneseV1,
        DatetimeNamesMonthPersianV1, DatetimeNamesMonthRocV1
    );
    section!(DatetimeNamesWeekdayV1, |b, d| names_list(b, &d.names));
    section!(DatetimeNamesDayperiodV1, |b, d| names_list(b, &d.names));
    b.0
}

/// The date field sets, lengths, alignments, year styles and time precisions the test data combines, by the names the
/// Go test reads.
const DATETIME_DATES: &[&str] = &["-", "D", "MD", "YMD", "DE", "MDE", "YMDE", "E", "M", "YM", "Y"];
const DATETIME_LENGTHS: &[&str] = &["-", "l", "m", "s"];
const DATETIME_ALIGNMENTS: &[&str] = &["-", "a", "c"];
const DATETIME_YEAR_STYLES: &[&str] = &["-", "a", "f", "e", "n"];
const DATETIME_TIMES: &[&str] = &["-", "h", "m", "s", "s1", "s2", "s3", "s9"];
const DATETIME_HOUR_CYCLES: &[&str] = &["-", "h11", "h12", "h23", "c12", "c24"];

/// The builder a test spec names: date fields, length, alignment, year style and time precision.
fn datetime_builder(spec: [&str; 5]) -> icu_datetime::fieldsets::builder::FieldSetBuilder {
    use icu_datetime::fieldsets::builder::{DateFields, FieldSetBuilder};
    use icu_datetime::options::{Alignment, Length, SubsecondDigits, TimePrecision, YearStyle};
    let mut b = FieldSetBuilder::default();
    b.date_fields = match spec[0] {
        "D" => Some(DateFields::D),
        "MD" => Some(DateFields::MD),
        "YMD" => Some(DateFields::YMD),
        "DE" => Some(DateFields::DE),
        "MDE" => Some(DateFields::MDE),
        "YMDE" => Some(DateFields::YMDE),
        "E" => Some(DateFields::E),
        "M" => Some(DateFields::M),
        "YM" => Some(DateFields::YM),
        "Y" => Some(DateFields::Y),
        _ => None,
    };
    b.length = match spec[1] {
        "l" => Some(Length::Long),
        "m" => Some(Length::Medium),
        "s" => Some(Length::Short),
        _ => None,
    };
    b.alignment = match spec[2] {
        "a" => Some(Alignment::Auto),
        "c" => Some(Alignment::Column),
        _ => None,
    };
    b.year_style = match spec[3] {
        "a" => Some(YearStyle::Auto),
        "f" => Some(YearStyle::Full),
        "e" => Some(YearStyle::WithEra),
        "n" => Some(YearStyle::NoEra),
        _ => None,
    };
    b.time_precision = match spec[4] {
        "h" => Some(TimePrecision::Hour),
        "m" => Some(TimePrecision::Minute),
        "s" => Some(TimePrecision::Second),
        "s1" => Some(TimePrecision::Subsecond(SubsecondDigits::S1)),
        "s2" => Some(TimePrecision::Subsecond(SubsecondDigits::S2)),
        "s3" => Some(TimePrecision::Subsecond(SubsecondDigits::S3)),
        "s9" => Some(TimePrecision::Subsecond(SubsecondDigits::S9)),
        _ => None,
    };
    b
}

/// ICU4X's output for a tag, an hour cycle preference, a builder spec and an instant in UTC, as psychoscript's
/// format_with_clock formats it, or `ERR build` when the builder doesn't build.
fn datetime_format(tag: &str, hc: &str, spec: [&str; 5], ms: i64) -> String {
    use icu_datetime::input::{TimeZone, UtcOffset, ZonedDateTime};
    use icu_datetime::preferences::HourCycle;
    use icu_time::zone::ZoneNameTimestamp;
    let locale: Locale = tag.parse().expect("tag");
    let mut prefs = DateTimeFormatterPreferences::from(&locale);
    match hc {
        "h11" => prefs.hour_cycle = Some(HourCycle::H11),
        "h12" => prefs.hour_cycle = Some(HourCycle::H12),
        "h23" => prefs.hour_cycle = Some(HourCycle::H23),
        "c12" => prefs.hour_cycle = Some(HourCycle::Clock12),
        "c24" => prefs.hour_cycle = Some(HourCycle::Clock24),
        _ => {}
    }
    let Ok(fset) = datetime_builder(spec).build_composite() else {
        return "ERR build".to_owned();
    };
    let Ok(formatter) = DateTimeFormatter::try_new(prefs, fset) else {
        return "ERR load".to_owned();
    };
    let base = ZonedDateTime::from_epoch_milliseconds_and_utc_offset(ms, UtcOffset::zero());
    let zone = TimeZone::from_iana_id("UTC")
        .with_offset(Some(UtcOffset::zero()))
        .with_zone_name_timestamp(ZoneNameTimestamp::from_epoch_seconds(ms.div_euclid(1000)));
    let input = ZonedDateTime { date: base.date, time: base.time, zone };
    formatter.format(&input).to_string()
}

/// The locales every calendar and field set combination is tried with.
const DATETIME_LOCALES: &[&str] = &[
    "en", "en-US", "en-GB", "de", "fr", "ja", "zh", "zh-Hant", "ko", "ar", "ar-EG", "fa", "he", "hi", "th", "ru",
    "es-419", "pt-BR", "am", "bn", "my", "km", "ur", "vi", "sr-Latn", "und", "en-u-nu-arab", "ja-JP-u-rg-uszzzz",
    "en-u-hc-h11", "fr-CA", "ta", "lo", "mr", "ne", "ckb", "ps", "uz-Arab", "en-IN",
];

/// Tags, hour cycles, field set specs, instants and ICU4X's output for each: every calendar and spec with a few
/// locales, the whole spec grid in English, and random specs with every test tag.
fn datetime_test(tags: &[String]) -> String {
    let mut rng = Rand(0xDA7E_F0E3);
    let mut out = String::new();
    let span: i64 = 8_640_000_000_000_000;
    let modern = (iso_rd(1900, 1, 1) - iso_rd(1970, 1, 1)) * 86_400_000;
    let instant = |rng: &mut Rand| -> i64 {
        match rng.below(4) {
            0 => rng.next() as i64 % span,
            1 => rng.next() as i64 % 100_000_000_000_000,
            _ => modern + (rng.next() % 6_000_000_000_000) as i64,
        }
    };
    // Random specs, keeping about one in eight that doesn't build.
    let spec = |rng: &mut Rand| -> [&'static str; 5] {
        loop {
            let s = [
                DATETIME_DATES[rng.below(DATETIME_DATES.len())],
                DATETIME_LENGTHS[rng.below(DATETIME_LENGTHS.len())],
                DATETIME_ALIGNMENTS[rng.below(DATETIME_ALIGNMENTS.len())],
                DATETIME_YEAR_STYLES[rng.below(DATETIME_YEAR_STYLES.len())],
                DATETIME_TIMES[rng.below(DATETIME_TIMES.len())],
            ];
            if datetime_builder(s).build_composite().is_ok() || rng.below(8) == 0 {
                return s;
            }
        }
    };
    let row = |tag: &str, hc: &str, s: [&str; 5], ms: i64, out: &mut String| {
        writeln!(out, "{tag}\t{hc}\t{}\t{ms}\t{}", s.join(" "), datetime_format(tag, hc, s, ms)).unwrap_or(());
    };

    // The whole grid in English, and the grid's field sets that build in the Japanese calendar before the eras.
    for d in DATETIME_DATES {
        for l in DATETIME_LENGTHS {
            for a in DATETIME_ALIGNMENTS {
                for y in DATETIME_YEAR_STYLES {
                    for t in DATETIME_TIMES {
                        let s = [*d, *l, *a, *y, *t];
                        row("en", "-", s, 1_614_870_367_089, &mut out);
                        if datetime_builder(s).build_composite().is_ok() {
                            row("en-u-ca-japanese", "-", s, -61_000_000_000_000, &mut out);
                        }
                    }
                }
            }
        }
    }

    // Every locale, calendar and hour cycle with random specs and instants.
    for base in DATETIME_LOCALES {
        for &(ca, _) in CALENDARS.iter().chain([("iso8601", AnyCalendarKind::Iso), ("islamic", AnyCalendarKind::Iso)].iter()) {
            let tag = if base.contains("-u-") { format!("{base}-ca-{ca}") } else { format!("{base}-u-ca-{ca}") };
            for _ in 0..12 {
                let s = spec(&mut rng);
                let ms = instant(&mut rng);
                let hc = DATETIME_HOUR_CYCLES[rng.below(DATETIME_HOUR_CYCLES.len())];
                row(&tag, hc, s, ms, &mut out);
            }
        }
    }

    // Every test tag with random specs, hour cycles and instants.
    for tag in tags {
        for _ in 0..4 {
            let s = spec(&mut rng);
            let ms = instant(&mut rng);
            let hc = DATETIME_HOUR_CYCLES[rng.below(DATETIME_HOUR_CYCLES.len())];
            row(tag, hc, s, ms, &mut out);
        }
    }
    out
}

// ---------- time zones ----------

/// A single or double placeholder pattern as text with U+0001 and U+0002 where the placeholders go.
fn double_placeholder(p: &icu_pattern::DoublePlaceholderPattern) -> String {
    use writeable::Writeable;
    p.interpolate(["\u{1}", "\u{2}"]).write_to_string().into_owned()
}

/// A zone-keyed name map: its count, then each BCP-47 zone and name.
fn zone_map(b: &mut Blob, m: &zerovec::ZeroMap<'_, icu_time::TimeZone, str>) {
    b.len(m.len());
    for (k, v) in m.iter() {
        b.str(un::<icu_time::TimeZone>(k).as_str());
        b.str(v);
    }
}

/// Generic metazone names: the defaults by metazone, then the overrides by zone.
fn generic_names(b: &mut Blob, d: &icu_datetime::provider::time_zones::MetazoneGenericNames<'_>) {
    b.len(d.defaults.len());
    for (k, v) in d.defaults.iter() {
        b.u8(un::<icu_time::provider::MetazoneId>(k).get());
        b.str(v);
    }
    zone_map(b, &d.overrides);
}

/// Specific metazone names: the defaults by metazone and variant, the overrides by zone and variant, then the
/// metazones whose standard long name is their generic standard name.
fn specific_names(b: &mut Blob, d: &icu_datetime::provider::time_zones::MetazoneSpecificNames<'_>) {
    use icu_time::provider::{MetazoneId, TimeZoneVariant};
    b.len(d.defaults.len());
    for (k, v) in d.defaults.iter() {
        let (mz, variant) = un::<(MetazoneId, TimeZoneVariant)>(k);
        b.u8(mz.get());
        b.u8(variant_idx(variant));
        b.str(v);
    }
    b.len(d.overrides.len());
    for (k, v) in d.overrides.iter() {
        let (tz, variant) = un::<(icu_time::TimeZone, TimeZoneVariant)>(k);
        b.str(tz.as_str());
        b.u8(variant_idx(variant));
        b.str(v);
    }
    b.len(d.use_standard.len());
    for mz in d.use_standard.iter() {
        b.u8(mz.get());
    }
}

/// The time zone blob: the magic; every IANA name ICU4X parses, lowercased, and its BCP-47 zone; each zone's metazone
/// periods as their start in quarter hours since the epoch, standard and daylight offsets in seconds, metazone and
/// membership kind; then the distinct tables and `attribute/locale` keys of the essentials, locations, root locations,
/// generic long, generic short, standard long, specific long and specific short names. The exemplar cities are left out:
/// only the VVV style reads them and JS has no option that selects it.
fn timezone_blob() -> Vec<u8> {
    use icu_datetime::provider::time_zones::*;
    use icu_time::provider::{MetazoneMembershipKind, TimezonePeriodsV1};
    use icu_time::zone::ZoneNameTimestamp;
    let mut b = Blob(Vec::new());
    b.0.extend_from_slice(b"ICU4XTIMEZONE24\0");

    // The IANA names, checked against the parser psychoscript calls.
    let parser = icu_time::zone::iana::IanaParserExtended::new();
    let mut names: BTreeMap<String, String> = BTreeMap::new();
    for z in parser.iter_all() {
        let tz = z.time_zone.as_str().to_owned();
        assert_eq!(icu_time::TimeZone::from_iana_id(z.normalized).as_str(), tz, "{}", z.normalized);
        names.insert(z.normalized.to_ascii_lowercase(), tz);
    }
    b.len(names.len());
    for (k, v) in &names {
        b.str(k);
        b.str(v);
    }

    // Each zone's periods, as TimezonePeriods::get reads them at each period's start.
    let periods = DataProvider::<TimezonePeriodsV1>::load(&icu_time::provider::Baked, Default::default())
        .expect("periods")
        .payload;
    let p = periods.get();
    let zones: BTreeSet<String> = names.values().cloned().chain(["unk".to_owned()]).collect();
    let mut rows = Vec::new();
    for tz in &zones {
        let Some(idx) = p.index.get(tz) else { continue };
        let entry = p.list.get(idx).expect("period list");
        let starts: Vec<ZoneNameTimestamp> = [ZoneNameTimestamp::far_in_past()]
            .into_iter()
            .chain(entry.variable.iter().map(|(t, _, _)| t.0))
            .collect();
        let id = icu_time::TimeZone(tz.parse().expect("zone"));
        let mut one = Blob(Vec::new());
        one.len(starts.len());
        for t in starts {
            let (os, mz) = p.get(id, t).expect("period");
            one.u32(u32::from_unaligned(t.to_unaligned()));
            one.u32(os.standard.to_seconds() as u32);
            match os.daylight {
                Some(d) => {
                    one.u8(1);
                    one.u32(d.to_seconds() as u32);
                }
                None => {
                    one.u8(0);
                    one.u32(0);
                }
            }
            match mz {
                Some(mz) => {
                    one.u8(mz.id.get());
                    one.u8(match mz.kind {
                        MetazoneMembershipKind::BehavesLikeGolden => 0,
                        MetazoneMembershipKind::CustomVariants => 1,
                        MetazoneMembershipKind::CustomTransitions => 2,
                        _ => panic!("membership kind"),
                    });
                }
                None => {
                    one.u8(0);
                    one.u8(0);
                }
            }
        }
        rows.push((tz.clone(), one.0));
    }
    b.len(rows.len());
    for (tz, one) in rows {
        b.str(&tz);
        b.0.extend_from_slice(&one);
    }

    macro_rules! section {
        ($m:ty, $f:expr) => {{
            let keys = datetime_tables::<$m, _>(&mut b, $f);
            datetime_keys(&mut b, keys);
        }};
    }
    section!(TimezoneNamesEssentialsV1, |b, d| {
        b.str(&d.offset_separator);
        b.str(&single_placeholder(&d.offset_pattern));
        b.str(&d.offset_unknown);
    });
    let locations = |b: &mut Blob, d: &Locations<'_>| {
        zone_map(b, &d.locations);
        b.str(&single_placeholder(&d.pattern_generic));
        b.str(&single_placeholder(&d.pattern_standard));
        b.str(&single_placeholder(&d.pattern_daylight));
        b.str(&double_placeholder(&d.pattern_partial_location));
    };
    section!(TimezoneNamesLocationsOverrideV1, locations);
    section!(TimezoneNamesLocationsRootV1, locations);
    section!(TimezoneNamesGenericLongV1, |b, d| generic_names(b, d));
    section!(TimezoneNamesGenericShortV1, |b, d| generic_names(b, d));
    section!(TimezoneNamesStandardLongV1, |b, d| generic_names(b, d));
    section!(TimezoneNamesSpecificLongV1, |b, d| specific_names(b, d));
    section!(TimezoneNamesSpecificShortV1, |b, d| specific_names(b, d));
    b.0
}

/// The zone styles the zone test data tries, by the field the Go test reads: specific, offset and generic, short and
/// long.
const ZONE_STYLES: &[&str] = &["z", "zzzz", "O", "OOOO", "v", "vvvv"];

/// ICU4X's output for a tag, a builder spec, a zone style, a BCP-47 zone, a UTC offset in seconds and an instant, as
/// psychoscript's format_with_clock formats it, or `ERR build` when the builder doesn't build.
fn zone_format(tag: &str, spec: [&str; 5], style: &str, tz: &str, offset: i32, ms: i64) -> String {
    use icu_datetime::fieldsets::builder::ZoneStyle;
    use icu_datetime::input::{UtcOffset, ZonedDateTime};
    use icu_time::zone::ZoneNameTimestamp;
    let locale: Locale = tag.parse().expect("tag");
    let prefs = DateTimeFormatterPreferences::from(&locale);
    let mut builder = datetime_builder(spec);
    builder.zone_style = Some(match style {
        "z" => ZoneStyle::SpecificShort,
        "zzzz" => ZoneStyle::SpecificLong,
        "O" => ZoneStyle::LocalizedOffsetShort,
        "OOOO" => ZoneStyle::LocalizedOffsetLong,
        "v" => ZoneStyle::GenericShort,
        _ => ZoneStyle::GenericLong,
    });
    let Ok(fset) = builder.build_composite() else {
        return "ERR build".to_owned();
    };
    let Ok(formatter) = DateTimeFormatter::try_new(prefs, fset) else {
        return "ERR load".to_owned();
    };
    let offset = UtcOffset::try_from_seconds(offset).expect("offset");
    let base = ZonedDateTime::from_epoch_milliseconds_and_utc_offset(ms, offset);
    let zone = icu_time::TimeZone(tz.parse().expect("zone"))
        .with_offset(Some(offset))
        .with_zone_name_timestamp(ZoneNameTimestamp::from_epoch_seconds(ms.div_euclid(1000)));
    let input = ZonedDateTime { date: base.date, time: base.time, zone };
    formatter.format(&input).to_string()
}

/// Tags, builder specs, zone styles, zones, offsets, instants and ICU4X's output for each: every zone in every style in
/// English, every zone with a few locales, and random zones and specs with every test tag. The offsets are the zone's
/// own standard or daylight offset at the instant when it has one, or another, so the fallbacks run.
fn timezone_test(tags: &[String]) -> String {
    use icu_time::provider::TimezonePeriodsV1;
    use icu_time::zone::ZoneNameTimestamp;
    let mut rng = Rand(0x7153_20E5);
    let mut out = String::new();
    let parser = icu_time::zone::iana::IanaParserExtended::new();
    let zones: Vec<String> = parser
        .iter()
        .map(|z| z.time_zone.as_str().to_owned())
        .chain(["unk".to_owned(), "utc".to_owned(), "gblon".to_owned()])
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect();
    let periods = DataProvider::<TimezonePeriodsV1>::load(&icu_time::provider::Baked, Default::default())
        .expect("periods")
        .payload;
    let modern = (iso_rd(1900, 1, 1) - iso_rd(1970, 1, 1)) * 86_400_000;
    let instant = |rng: &mut Rand| -> i64 {
        match rng.below(8) {
            0 => (rng.next() % 8_640_000_000_000_000) as i64 * if rng.below(2) == 0 { 1 } else { -1 },
            1 => [0, 1_000, 63_593_070_000, 576_041_460_000][rng.below(4)],
            _ => modern + (rng.next() % 6_400_000_000_000) as i64,
        }
    };
    let offset = |rng: &mut Rand, tz: &str, ms: i64| -> i32 {
        let t = ZoneNameTimestamp::from_epoch_seconds(ms.div_euclid(1000));
        let own = periods.get().get(icu_time::TimeZone(tz.parse().expect("zone")), t);
        match (rng.below(8), own) {
            (0..=3, Some((os, _))) => os.standard.to_seconds(),
            (4..=5, Some((os, _))) => os.daylight.unwrap_or(os.standard).to_seconds(),
            (6, _) => [0, 3600, -18_000, 19_800, 20_700, -1_234, 45_296, 50_400][rng.below(8)],
            _ => (rng.below(113) as i32 - 56) * 900,
        }
    };
    let spec = |rng: &mut Rand| -> [&'static str; 5] {
        match rng.below(4) {
            0 => ["-", "-", "-", "-", ["h", "m", "s"][rng.below(3)]],
            1 => ["-", "-", "-", "-", "-"],
            _ => loop {
                let s = [
                    DATETIME_DATES[rng.below(DATETIME_DATES.len())],
                    DATETIME_LENGTHS[rng.below(DATETIME_LENGTHS.len())],
                    DATETIME_ALIGNMENTS[rng.below(DATETIME_ALIGNMENTS.len())],
                    DATETIME_YEAR_STYLES[rng.below(DATETIME_YEAR_STYLES.len())],
                    DATETIME_TIMES[rng.below(DATETIME_TIMES.len())],
                ];
                if datetime_builder(s).build_composite().is_ok() || rng.below(8) == 0 {
                    return s;
                }
            },
        }
    };
    let row = |tag: &str, s: [&str; 5], style: &str, tz: &str, off: i32, ms: i64, out: &mut String| {
        let got = zone_format(tag, s, style, tz, off, ms);
        writeln!(out, "{tag}\t{}\t{style}\t{tz}\t{off}\t{ms}\t{got}", s.join(" ")).unwrap_or(());
    };

    // Every zone in every style in English, at an hour, at its own offsets and others.
    for tz in &zones {
        for style in ZONE_STYLES {
            for _ in 0..3 {
                let ms = instant(&mut rng);
                let off = offset(&mut rng, tz, ms);
                row("en", ["-", "-", "-", "-", "h"], style, tz, off, ms, &mut out);
            }
        }
    }

    // Every zone with a few locales and random specs.
    for tag in DATETIME_LOCALES {
        for tz in &zones {
            if rng.below(4) != 0 {
                continue;
            }
            let ms = instant(&mut rng);
            let off = offset(&mut rng, tz, ms);
            row(tag, spec(&mut rng), ZONE_STYLES[rng.below(ZONE_STYLES.len())], tz, off, ms, &mut out);
        }
    }

    // Every test tag with random zones, specs and instants.
    for tag in tags {
        for _ in 0..3 {
            let tz = &zones[rng.below(zones.len())];
            let ms = instant(&mut rng);
            let off = offset(&mut rng, tz, ms);
            row(tag, spec(&mut rng), ZONE_STYLES[rng.below(ZONE_STYLES.len())], tz, off, ms, &mut out);
        }
    }
    out
}

/// IANA names and the BCP-47 zone ICU4X's IanaParser gives each: every name ICU4X knows as written, lowercased and
/// uppercased, and names it doesn't.
fn timezone_iana_test() -> String {
    let parser = icu_time::zone::iana::IanaParserExtended::new();
    let mut inputs: BTreeSet<String> = BTreeSet::new();
    for z in parser.iter_all() {
        inputs.insert(z.normalized.to_owned());
        inputs.insert(z.normalized.to_ascii_lowercase());
        inputs.insert(z.normalized.to_ascii_uppercase());
    }
    for s in [
        "", " UTC", "UTC ", ":UTC", "/UTC", "Etc", "Etc/", "europe", "Europe/", "Europe/Londo", "Europe/London/",
        "EST5EDT,M3.2.0,M11.1.0", "unk", "Etc/Unknown", "_utc", "Ütc", "America//New_York", "localtime", "Local",
        "/usr/share/zoneinfo/UTC",
    ] {
        inputs.insert(s.to_owned());
    }
    let mut out = String::new();
    for s in inputs {
        writeln!(out, "{s}\t{}", icu_time::TimeZone::from_iana_id(&s).as_str()).unwrap_or(());
    }
    out
}

/// A zone variant's index: 0 for standard, 1 for daylight.
fn variant_idx(v: icu_time::provider::TimeZoneVariant) -> u8 {
    match v {
        icu_time::provider::TimeZoneVariant::Standard => 0,
        icu_time::provider::TimeZoneVariant::Daylight => 1,
        _ => panic!("zone variant"),
    }
}

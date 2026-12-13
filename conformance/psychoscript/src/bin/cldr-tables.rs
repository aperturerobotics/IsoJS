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
//!
//! It formats the Go files with `gofmt`, which must be on the path.
//!
//! The Go side ports the fallback algorithm and the formatter's symbol and digit lookups; the test data checks the
//! port against ICU4X itself.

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

    // Format the Go files as the repository keeps them.
    let status = std::process::Command::new("gofmt")
        .arg("-w")
        .arg(dir.join("fallback_data.go"))
        .arg(dir.join("decimal_data.go"))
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
    "// Code generated by conformance/psychoscript/src/bin/cldr-tables.rs from ICU4X 2.4's compiled data; DO NOT EDIT.\n\npackage cldr\n\n"
        .to_owned()
}

/// The likely subtags and parent locales, as Go maps.
fn fallback_go() -> String {
    let likely = load_singleton::<LocaleLikelySubtagsLanguageV1>();
    let likely = likely.get();
    let mut out = header();

    let mut language = BTreeMap::new();
    for (lang, sr) in likely.language.iter() {
        let (s, _r): (Script, Region) = un(sr);
        language.insert(lang.try_into_tinystr().expect("language").to_string(), s.as_str().to_owned());
    }
    out.push_str("// likelyScript maps a language to its likely script.\nvar likelyScript = map[string]string{\n");
    for (k, v) in &language {
        writeln!(out, "\t{}: {},", quote(k), quote(v)).unwrap_or(());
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
        "// likelyRegionScript maps a language and region, joined by a hyphen, to their likely script where it isn't\n// the language's own.\nvar likelyRegionScript = map[string]string{\n",
    );
    for (k, v) in &region {
        writeln!(out, "\t{}: {},", quote(k), quote(v)).unwrap_or(());
    }
    out.push_str("}\n\n");

    let parents = load_singleton::<LocaleParentsV1>();
    out.push_str("// parents maps a locale to its explicit parent, where it isn't the one the algorithm derives.\nvar parents = map[string]Locale{\n");
    for (child, parent) in parents.get().parents.iter() {
        let (l, s, r): (Language, Option<Script>, Option<Region>) = un(parent);
        writeln!(
            out,
            "\t{}: {{Language: {}, Script: {}, Region: {}}},",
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
        "// decimalSymbolsIndex maps a numbering system (empty for the locale's own) and a data locale, joined by a slash,\n// to their entry in decimalSymbols.\nvar decimalSymbolsIndex = map[string]uint8{\n",
    );
    for (k, v) in &keys {
        writeln!(out, "\t{}: {v},", quote(k)).unwrap_or(());
    }
    out.push_str("}\n\n");

    out.push_str("// decimalDigits maps a numbering system to its digits zero to nine.\nvar decimalDigits = map[string][10]rune{\n");
    for id in digit_ids {
        let req = DataRequest { id: id.as_borrowed(), ..Default::default() };
        let digits = DataProvider::<DecimalDigitsV1>::load(&Decimals, req).expect("digits").payload;
        let list: Vec<String> = digits.get().iter().map(|c| format!("'{}'", escape(*c))).collect();
        writeln!(out, "\t{}: {{{}}},", quote(id.marker_attributes.as_str()), list.join(", ")).unwrap_or(());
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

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

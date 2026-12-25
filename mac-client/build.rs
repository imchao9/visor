use std::fs;
use std::path::Path;

fn read_mac_build_from_version_json() -> Option<String> {
    let raw = fs::read_to_string(Path::new("../VERSION.json")).ok()?;
    let mac_idx = raw.find("\"mac\"")?;
    let tail = &raw[mac_idx..];
    let build_idx = tail.find("\"build\"")?;
    let after_key = &tail[build_idx + "\"build\"".len()..];
    let colon_idx = after_key.find(':')?;
    let digits: String = after_key[colon_idx + 1..]
        .chars()
        .skip_while(|c| c.is_whitespace())
        .take_while(|c| c.is_ascii_digit())
        .collect();
    if digits.is_empty() {
        None
    } else {
        Some(digits)
    }
}

fn main() {
    println!("cargo:rerun-if-env-changed=VISOR_BUILD_NUMBER");
    println!("cargo:rerun-if-changed=../VERSION.json");

    let build = std::env::var("VISOR_BUILD_NUMBER")
        .ok()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty() && s.chars().all(|c| c.is_ascii_digit()))
        .or_else(read_mac_build_from_version_json)
        .unwrap_or_else(|| "1".to_string());

    println!("cargo:rustc-env=VISOR_BUILD_NUMBER={}", build);
}

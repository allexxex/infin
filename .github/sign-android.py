"""Sign only the verified Android build outputs, on a fresh protected runner."""
import base64
import hashlib
import os
from pathlib import Path
import re
import ssl
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile

FINGERPRINT = "724793ba076dd3f45b25326a775269e040afc2370c991ad7d3983428db85def0"
PACKAGE = "app.infin.workspace"
ABIS = ("arm64-v8a", "armeabi-v7a", "x86_64", "universal")


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def sha(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def payload(path):
    with zipfile.ZipFile(path) as apk:
        entries = apk.infolist()
        require(len(set(apk.namelist())) == len(entries), "Duplicate APK entry")
        entries_by_hash = {}
        for entry in entries:
            with apk.open(entry) as stream:
                entries_by_hash[entry.filename] = hashlib.file_digest(stream, "sha256").hexdigest()
        return entries_by_hash


def build_tools():
    if len(sys.argv) == 4:  # Trusted local SDK for an offline rehearsal.
        return Path(sys.argv[3])
    root = Path(os.environ["ANDROID_HOME"]) / "build-tools"
    versions = [d for d in root.iterdir() if re.fullmatch(r"\d+\.\d+\.\d+", d.name)
                and int(d.name.split(".")[0]) >= 35]
    require(versions, "Install Android SDK build-tools 35 or newer")
    return max(versions, key=lambda d: tuple(map(int, d.name.split("."))))


def run(*args, password=None):
    result = subprocess.run(args, input=(password + "\n").encode() if password else b"",
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=90)
    require(result.returncode == 0, f"Failed Android tool: {Path(args[0]).name}")
    return result.stdout.decode("utf-8", errors="replace")


def main():
    # Remove secrets from the environment before invoking any child processes.
    encoded = os.environ.pop("INFIN_ANDROID_STORE_B64", "")
    password = os.environ.pop("INFIN_ANDROID_STORE_PASSWORD", "")
    require(encoded and password, "Missing Android release secrets. Signing aborted.")
    source, dest = map(Path, sys.argv[1:3])
    tools = build_tools()
    signer = ("java", "-jar", tools / "lib/apksigner.jar")
    manifest = ET.parse("platforms/android/AndroidManifest.xml").getroot()
    android = "{http://schemas.android.com/apk/res/android}"
    version = manifest.get(android + "versionName", "")
    require(manifest.get("package") == PACKAGE and re.fullmatch(r"\d+\.\d+\.\d+", version),
            "Invalid Android package or version")
    major, minor, patch = map(int, version.split("."))
    code = major * 10000 + minor * 100 + patch
    require(minor < 100 and patch < 100 and 317 <= code <= 2_100_000_000
            and manifest.get(android + "versionCode") == str(code),
            "Invalid Android release version")
    names = [f"infin-android-{abi}-preview.apk" for abi in ABIS]
    lines = (source / "unsigned-sha256.txt").read_text(encoding="ascii").splitlines()
    require(len(lines) == len(names) and sorted(p.name for p in source.glob("*.apk")) == sorted(names),
            "Expected exactly four APKs")
    for name in names:
        apk = source / name
        require(not apk.is_symlink() and f"{sha(apk)}  {name}" in lines, "Unexpected input digest")
        badge = run(tools / "aapt2", "dump", "badging", apk)
        require(badge.startswith(f"package: name='{PACKAGE}' versionCode='{code}' versionName='{version}' "),
                "Update the Android application ID or version code before release")
    dest.mkdir(mode=0o700, exist_ok=False)
    checksums = []
    with tempfile.TemporaryDirectory(prefix="infin-sign-") as work:
        key = Path(work) / "release.p12"
        key.write_bytes(base64.b64decode(encoded, validate=True))
        key.chmod(0o600)
        for name in names:
            original, signed = source / name, dest / name
            run(*signer, "sign", "--ks", key, "--ks-type", "PKCS12", "--ks-key-alias", "infin-release",
                "--ks-pass", "stdin", "--v1-signing-enabled", "false", "--v2-signing-enabled", "true",
                "--v3-signing-enabled", "true", "--v4-signing-enabled", "false",
                "--out", signed, original, password=password)
            # Build Tools 37 changed "Signer #1" to "V3.0 Signer:". Pin
            # the actual DER certificate independently of the diagnostic label.
            report = run(*signer, "verify", "--verbose", "--print-certs-pem", signed)
            blocks = re.findall(r"-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----", report, re.S)
            require(len(blocks) == 1, "Expected exactly one signing certificate")
            fingerprint = hashlib.sha256(ssl.PEM_cert_to_DER_cert(blocks[0])).hexdigest()
            require(fingerprint == FINGERPRINT, "Unexpected signing certificate. Release blocked.")
            require(re.search(r"^Verified using v3 scheme .*: true\s*$", report, re.M), "Missing v3 signature")
            run(tools / "zipalign", "-P", "16", "-c", "4", signed)
            require(payload(signed) == payload(original), "APK contents changed during signing")
            checksums.append(f"{sha(signed)}  {name}\n")
            print(f"Verified {name} · versionCode {code} · SHA-256 {FINGERPRINT}")
    (dest / "android-sha256.txt").write_text("".join(checksums), encoding="ascii", newline="\n")


if __name__ == "__main__":
    main()

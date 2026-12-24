"""Build CodexProxy for Windows x64, Apple Silicon, or both."""

import argparse
import hashlib
import os
from pathlib import Path
import plistlib
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import urllib.request
import zipfile
from contextlib import contextmanager


ROOT = Path(__file__).resolve().parent
MAC = ROOT / "macos"
CACHE = ROOT / ".build"
DIST = ROOT / "dist"
WIN_NAME = "CodexProxy.exe"
MAC_NAME = "CodexProxy-macOS-arm64.zip"
SIGNER = "apple-codesign-0.29.0-x86_64-pc-windows-msvc"
SIGNER_URL = f"https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign/0.29.0/{SIGNER}.zip"
SIGNER_SHA256 = "54bb500e2da7a8de02fcae0f331d1cac6e6d7173b4281042ff9c528ba3159aaa"


def project_dir(path):
    if not path.resolve().is_relative_to(ROOT):
        raise ValueError(f"Output directory is outside the project: {path}")
    path.mkdir(parents=True, exist_ok=True)
    return path


@contextmanager
def build_lock():
    if sys.platform != "win32":
        yield
        return
    import msvcrt
    with (CACHE / "build.lock").open("a+b") as lock:
        lock.seek(0)
        try:
            msvcrt.locking(lock.fileno(), msvcrt.LK_NBLCK, 1)
        except OSError as exc:
            raise RuntimeError("另一个打包任务正在运行，请稍后重试。") from exc
        try:
            yield
        finally:
            lock.seek(0)
            msvcrt.locking(lock.fileno(), msvcrt.LK_UNLCK, 1)


def windows_signer(work):
    # Verify the pinned release before unpacking, including on offline rebuilds.
    package = CACHE / (SIGNER + ".zip")
    if not package.is_file() or hashlib.sha256(package.read_bytes()).hexdigest() != SIGNER_SHA256:
        print("正在下载 macOS 签名工具…", flush=True)
        request = urllib.request.Request(SIGNER_URL, headers={"User-Agent": "CodexProxy-build"})
        with urllib.request.urlopen(request, timeout=60) as response:
            data = response.read(16 * 1024 * 1024)
        if hashlib.sha256(data).hexdigest() != SIGNER_SHA256:
            raise ValueError("签名工具校验失败，请检查网络后重试。")
        download = work / "signer.zip"
        download.write_bytes(data)
        os.replace(download, package)
    tool = work / "rcodesign.exe"
    with zipfile.ZipFile(package) as z:
        tool.write_bytes(z.read(f"{SIGNER}/rcodesign.exe"))
    return tool


def build_windows(work=None):
    ps = Path(os.environ["SystemRoot"]) / "System32/WindowsPowerShell/v1.0/powershell.exe"
    args = [str(ps), "-NoProfile", "-File", str(ROOT / "build.ps1"), "-Target", "windows"]
    if work:
        args.extend(["-Stage", work.name])
    subprocess.run(args, cwd=ROOT, check=True)
    binary = (work or ROOT) / WIN_NAME
    with binary.open("rb") as f:
        header = f.read(64)
        f.seek(struct.unpack_from("<I", header, 60)[0])
        if header[:2] != b"MZ" or f.read(6) != b"PE\0\0\x64\x86":
            raise ValueError("Windows 输出不是有效的 x64 程序。")
    return binary


def publish(files):
    # Leave any unrelated files in dist intact. Restore earlier outputs on a failed replacement.
    project_dir(DIST)
    replaced = []
    try:
        for source in files:
            dest = DIST / source.name
            previous = None
            if dest.is_symlink():
                raise ValueError(f"拒绝替换链接文件：{dest.name}")
            if dest.exists():
                previous = source.with_suffix(".previous")
                shutil.copy2(dest, previous)
            os.replace(source, dest)
            replaced.append((dest, previous))
    except Exception:
        for dest, previous in reversed(replaced):
            if previous is None:
                dest.unlink()
            else:
                os.replace(previous, dest)
        raise


def make_icns(ico, dest):
    data = ico.read_bytes()
    reserved, kind, count = struct.unpack_from("<HHH", data)
    if (reserved, kind) != (0, 1):
        raise ValueError("Invalid ICO header")
    tags = {16: [b"icp4"], 32: [b"icp5", b"ic11"], 64: [b"icp6", b"ic12"],
            128: [b"ic07"], 256: [b"ic08", b"ic13"]}
    images = {}
    for i in range(count):
        w, h, length, offset = struct.unpack_from("<BB6xII", data, 6 + i * 16)
        size = w or 256
        if w != h or size not in tags:
            continue
        png = data[offset:offset + length]
        if (len(png) != length or not png.startswith(b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
                or struct.unpack_from(">II", png, 16) != (size, size)):
            raise ValueError(f"Invalid {size} px PNG icon")
        images[size] = png
    if images.keys() != tags.keys():
        raise ValueError("Missing icon sizes in Switch.ico")
    chunks = b"".join(struct.pack(">4sI", tag, len(images[size]) + 8) + images[size]
                      for size, variants in tags.items() for tag in variants)
    dest.write_bytes(struct.pack(">4sI", b"icns", len(chunks) + 8) + chunks)


def build_mac(work, go):
    app = work / "CodexProxy.app"
    contents = app / "Contents"
    resources = contents / "Resources"
    binary = contents / "MacOS" / "CodexProxy"
    resources.mkdir(parents=True)
    binary.parent.mkdir()
    shutil.copyfile(MAC / "Info.plist", contents / "Info.plist")
    make_icns(ROOT / "Switch.ico", resources / "Switch.icns")

    env = dict(os.environ, GOOS="darwin", GOARCH="arm64", CGO_ENABLED="0", GOWORK="off",
               MACOSX_DEPLOYMENT_TARGET="12.0", GOARM64="v8.0",
               GOPATH=str(project_dir(CACHE / "go")), GOCACHE=str(project_dir(CACHE / "gocache")),
               GOMODCACHE=str(project_dir(CACHE / "modules")), GOTMPDIR=str(work))
    if sys.platform == "win32":
        env.update(APPDATA=str(work), LOCALAPPDATA=str(work))
        proxy = urllib.request.getproxies().get("https")
        if proxy:
            env.setdefault("HTTPS_PROXY", proxy)
    subprocess.run([go, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                    "-ldflags", "-s -w", "-o", str(binary), "./macos"],
                   cwd=ROOT, env=env, check=True)
    with binary.open("rb") as f:
        magic, cpu, _, kind = struct.unpack("<IIII", f.read(16))
    if (magic, cpu, kind) != (0xFEEDFACF, 0x0100000C, 2):
        raise ValueError("Expected an arm64 Mach-O executable")
    binary.chmod(0o755)

    def go_dir(*args):
        directory = subprocess.check_output([go, *args], cwd=ROOT, env=env, encoding="utf-8").strip()
        if not Path(directory).is_absolute():
            raise ValueError("Go returned an invalid module directory")
        return Path(directory)

    goroot = go_dir("env", "GOROOT")
    purego = go_dir("list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "github.com/ebitengine/purego")
    shutil.copyfile(goroot / "LICENSE", resources / "Go-LICENSE.txt")
    shutil.copyfile(purego / "LICENSE", resources / "Purego-LICENSE.txt")
    return app, binary


def check_seal(contents, binary):
    # Ad-hoc signatures have no CMS certificate. Check payload and bundle hashes.
    seal = contents / "_CodeSignature" / "CodeResources"
    files = plistlib.loads(seal.read_bytes())["files2"]
    for resource in (contents / "Resources").iterdir():
        key = resource.relative_to(contents).as_posix()
        if hashlib.sha256(resource.read_bytes()).digest() != files[key]["hash2"]:
            raise ValueError(f"Invalid resource seal for {key}")

    image = binary.read_bytes()
    offset = 32
    for _ in range(struct.unpack_from("<I", image, 16)[0]):
        command, length = struct.unpack_from("<II", image, offset)
        if command == 0x1D:  # LC_CODE_SIGNATURE
            start, size = struct.unpack_from("<II", image, offset + 8)
            break
        offset += length
    else:
        raise ValueError("Missing code signature")
    signature = image[start:start + size]
    magic, _, count = struct.unpack_from(">III", signature)
    slots = dict(struct.unpack_from(">II", signature, 12 + n * 8) for n in range(count))
    directory = signature[slots[0]:]
    tag, _, _, flags, pos, _, special, pages, limit, width, kind, _, power = struct.unpack_from(">9I4B", directory)
    if (magic != 0xFADE0CC0 or tag != 0xFADE0C02 or not flags & 2 or special < 3
            or limit != start or width != 32 or kind != 2 or not 12 <= power <= 16):
        raise ValueError("Invalid ad-hoc code directory")
    step = 1 << power
    if pages != (limit + step - 1) // step:
        raise ValueError("Incorrect signed page count")
    for index, source in [(-1, contents / "Info.plist"), (-3, seal)]:
        at = pos + index * width
        if hashlib.sha256(source.read_bytes()).digest() != directory[at:at + width]:
            raise ValueError(f"Invalid signature for {source.name}")
    for index in range(pages):
        page = image[index * step:min((index + 1) * step, limit)]
        at = pos + index * width
        if hashlib.sha256(page).digest() != directory[at:at + width]:
            raise ValueError(f"Invalid signature for page {index}")


def sign(app, binary, rcodesign):
    if rcodesign:
        config = app.parent / "signing.toml"
        config.write_text("", encoding="utf-8")
        subprocess.run([str(rcodesign), "sign", "--config-file", str(config),
                        "--timestamp-url", "none", str(app)], check=True)
        check_seal(app / "Contents", binary)
    else:
        subprocess.run(["/usr/bin/codesign", "--force", "--sign", "-", str(app)], check=True)
    if sys.platform == "darwin":
        subprocess.run(["/usr/bin/codesign", "--verify", "--strict", str(app)], check=True)
    if not (app / "Contents" / "_CodeSignature" / "CodeResources").is_file():
        raise ValueError("Bundle signature missing")


def archive(app, binary, output):
    with zipfile.ZipFile(output, "w") as z:
        for path in [app, *sorted(app.rglob("*"))]:
            info = zipfile.ZipInfo.from_file(path, path.relative_to(app.parent).as_posix())
            info.create_system = 3
            if path.is_dir():
                info.external_attr = ((stat.S_IFDIR | 0o755) << 16) | 0x10
                z.writestr(info, b"")
            else:
                mode = 0o755 if path == binary else 0o644
                info.external_attr = (stat.S_IFREG | mode) << 16
                info.compress_type = zipfile.ZIP_DEFLATED
                with path.open("rb") as src, z.open(info, "w") as dest:
                    shutil.copyfileobj(src, dest)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", choices=("windows", "macos", "all"),
                        default={"win32": "windows", "darwin": "macos"}.get(sys.platform))
    parser.add_argument("--rcodesign", type=Path, help="Absolute path to the rcodesign executable")
    args = parser.parse_args()
    if not args.target:
        parser.error("Specify --target windows or --target macos")
    if args.target in ("windows", "all") and sys.platform != "win32":
        parser.error("The Windows target requires Windows and .NET Framework 4.8")
    if args.target == "windows":
        if args.rcodesign:
            parser.error("--rcodesign applies only to the macOS target")
        build_windows()
        return
    go = shutil.which(os.environ.get("GO") or "go")
    if not go:
        parser.error("需要 Go 1.25 或更高版本，请安装后重新打包。")
    if args.rcodesign:
        if not args.rcodesign.is_absolute() or not args.rcodesign.is_file():
            parser.error("--rcodesign requires an absolute executable path")
    elif sys.platform not in ("win32", "darwin"):
        parser.error("Specify --rcodesign or run on macOS with codesign installed.")
    project_dir(CACHE)
    with build_lock(), tempfile.TemporaryDirectory(prefix="codexproxy-", dir=CACHE) as temp:
        work = Path(temp)
        os.environ.update(TEMP=temp, TMP=temp, TMPDIR=temp)
        outputs = []
        if args.target == "all":
            print("[1/3] 正在编译 Windows x64…", flush=True)
            outputs.append(build_windows(work))
            print("[2/3] 正在编译 macOS M 系列…", flush=True)
        signer = args.rcodesign
        if not signer and sys.platform == "win32":
            signer = windows_signer(work)
        app, binary = build_mac(work, go)
        sign(app, binary, signer)
        package = work / MAC_NAME
        archive(app, binary, package)
        with zipfile.ZipFile(package) as z:
            info = z.getinfo(binary.relative_to(work).as_posix())
            if z.testzip() or (info.external_attr >> 16) & 0o777 != 0o755:
                raise ValueError("Mac 归档或执行权限校验失败。")
        if args.target == "all":
            print("[3/3] 两个版本已通过检查，正在更新 dist…", flush=True)
            outputs.append(package)
            publish(outputs)
            for output in outputs:
                print(DIST / output.name)
        else:
            os.replace(package, ROOT / MAC_NAME)
            print(ROOT / MAC_NAME)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError, zipfile.BadZipFile) as error:
        sys.exit(f"打包失败：{error}")

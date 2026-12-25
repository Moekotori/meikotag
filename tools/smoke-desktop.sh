#!/usr/bin/env bash
set -euo pipefail
# A real window must mount the editor before the initial import is dispatched.
python3 - "$@" <<'PY'
import os, pathlib, sqlite3, subprocess, sys, tempfile, time, wave

with tempfile.TemporaryDirectory() as tmp:
    root = pathlib.Path(tmp).resolve()
    song = root / "春 #1.wav"
    db = root / "library.sqlite"
    with wave.open(str(song), "wb") as audio:
        audio.setparams((1, 2, 44100, 0, "NONE", "NONE"))
        audio.writeframes(bytes(88200))
    binary = str(pathlib.Path(sys.argv[1]).resolve())
    env = os.environ.copy()
    env.update(HOME=str(root), XDG_DATA_HOME=str(root))
    if sys.platform.startswith("linux"):
        runtime = root / "runtime"
        runtime.mkdir(mode=0o700)
        # Keep WSL/Wayland connected while isolating this test's instance lock.
        display = env.get("WAYLAND_DISPLAY")
        if display and not os.path.isabs(display) and env.get("XDG_RUNTIME_DIR"):
            env["WAYLAND_DISPLAY"] = os.path.join(env["XDG_RUNTIME_DIR"], display)
        env.update(XDG_CONFIG_HOME=str(root), XDG_RUNTIME_DIR=str(runtime))
        db = root / "meikotag" / "library.sqlite"
        args = ["--desktop", "--"]
    else:
        args = ["-library", str(db), "--"]
    proc = subprocess.Popen([binary, *args, str(song)], env=env)
    requested = {str(song)}
    try:
        for _ in range(80):
            time.sleep(0.1)
            if proc.poll() is not None:
                sys.exit(f"Desktop exited during launch ({proc.returncode})")
            if db.exists():
                try:
                    conn = sqlite3.connect(db.as_uri() + "?mode=ro", uri=True, timeout=0.1)
                    try:
                        paths = {row[0] for row in conn.execute("SELECT path FROM tracks")}
                    finally:
                        conn.close()
                except sqlite3.OperationalError:
                    continue
                if requested <= paths:
                    if sys.platform.startswith("linux") and len(requested) == 1:
                        other = root / "-冬 & 100% #2.wav"
                        other.write_bytes(song.read_bytes())
                        requested.add(str(other))
                        subprocess.run([binary, *args, other.name], cwd=root, env=env, check=True, timeout=4)
                        continue
                    if sys.platform.startswith("linux") and len(requested) == 2 and len(sys.argv) > 2:
                        other = root / "秋 100% #3.wav"
                        other.write_bytes(song.read_bytes())
                        requested.add(str(other))
                        subprocess.run(["gio", "launch", sys.argv[2], str(other)], env=env, check=True, timeout=4)
                        continue
                    if sys.platform == "darwin" and len(requested) == 1:
                        # Deliver an actual open-document event to the running bundle.
                        other = root / "冬 #2.wav"
                        other.write_bytes(song.read_bytes())
                        requested.add(str(other))
                        bundle = pathlib.Path(sys.argv[1]).resolve().parents[2]
                        subprocess.run(["open", "-a", str(bundle), str(other)], check=True, timeout=4)
                        continue
                    print("Desktop imported the selected WAV files")
                    break
        else:
            sys.exit("Timed out waiting for the desktop import")
    finally:
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
PY

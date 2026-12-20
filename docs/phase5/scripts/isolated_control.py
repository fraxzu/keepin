# Positive control for Codex's isolated.py (RC3-01, RC3-02): leftovers Keepin
# can prove are its own still go, at start-up and with -keepin-remove-data,
# while the look-alikes beside them stay. Same harness as isolated.py:
# a temporary profile beside the EXE, KEEPIN_DATA_DIR, WM_CLOSE; no screen
# capture, no clipboard.
import subprocess as sp, os, pathlib, json, tempfile, time, hashlib, datetime, sys
P = pathlib.Path
exe = P(sys.argv[2]).resolve()
assert hashlib.sha256(exe.read_bytes()).hexdigest() == sys.argv[3]
mode = sys.argv[1]
sha = lambda b: hashlib.sha256(b).hexdigest()
for i in range(3):
    with tempfile.TemporaryDirectory(dir=exe.parent) as td:
        d = P(td).resolve()
        part = 'staging/yt-dlp-2026.12.12.part'
        keepin_part = b'bytes Keepin confirmed writing'
        hist = b'{"schemaVersion":1}\n'
        own_copy = '.history.json-0123456789abcdef-' + sha(hist) + '.tmp'
        own_log_copy = 'logs/.keepin.log-0123456789abcdef-' + sha(b'x\n') + '.tmp'
        files = {part: keepin_part, own_copy: hist, own_log_copy: b'x\n'}
        mine = {'.history.json-family.mp4': b'personal file',
                '.history.json-0123456789abcdef-' + sha(b'other') + '.tmp': b'personal file',
                'staging/film.mp4': b'personal file'}
        (d / 'settings.json').write_text('{}')
        since = (datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(seconds=4)).isoformat()
        (d / 'owned.json').write_text(json.dumps(dict(schemaVersion=1, files={
            part: dict(open=True, since=since, partSize=len(keepin_part), partSha256=sha(keepin_part))})))
        for n, b in {**files, **mine}.items():
            f = d / n
            f.parent.mkdir(parents=True, exist_ok=True)
            f.write_bytes(b)
        env = {**os.environ, 'KEEPIN_DATA_DIR': str(d)}
        if mode == 'remove':
            r = sp.run([exe, '-keepin-remove-data', str(d)], env=env, timeout=12)
            assert not r.returncode and not (d / 'settings.json').exists()
        else:
            import win32gui, win32process, win32con
            p = sp.Popen([exe], env=env)
            wins = []
            def check(h, x):
                if win32process.GetWindowThreadProcessId(h)[1] == p.pid and win32gui.IsWindowVisible(h) and win32gui.GetWindowText(h) == 'Keepin':
                    wins.append(h)
            try:
                for _ in range(100):
                    win32gui.EnumWindows(check, None)
                    if wins: break
                    time.sleep(.06)
                assert wins
                time.sleep(.4)
                win32gui.PostMessage(wins[0], win32con.WM_CLOSE, 0, 0)
                assert p.wait(timeout=6) == 0
            finally:
                if p.poll() is None: p.terminate(); p.wait()
        kept = [n for n in files if (d / n).exists()]
        lost = [n for n, b in mine.items() if not (d / n).is_file() or (d / n).read_bytes() != b]
        print(mode, i + 1, "Keepin's still there:", kept, "personal lost:", lost, flush=True)

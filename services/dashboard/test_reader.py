from contextlib import ExitStack
import json
import tempfile
import threading
import unittest
from pathlib import Path
from urllib.request import ProxyHandler, build_opener
from urllib.error import HTTPError
from unittest.mock import patch
from services.dashboard import server


class DashboardTest(unittest.TestCase):
    def test_reader(self):
        with tempfile.TemporaryDirectory() as root, patch.object(server, "RUNS_DIR", Path(root)):
            nd = Path(root, "test/output/novel")
            (nd / "meta").mkdir(parents=True)
            chapters = nd / "chapters"
            chapters.mkdir()
            for name in ("01.md", "100.md", "100.md.pre-rewrite.md", "0.md", "001.md"):
                (chapters / name).write_text("正文", encoding="utf8")
            with server.ThreadingHTTPServer(("127.0.0.1", 0), server.Handler) as http, ExitStack() as cleanup:
                threading.Thread(target=http.serve_forever, daemon=True).start()
                cleanup.callback(http.shutdown)
                urlopen = build_opener(ProxyHandler({})).open
                def get(path):
                    with urlopen(f"http://127.0.0.1:{http.server_port}/api/novels{path}") as r:
                        return json.load(r)
                self.assertEqual(get("")["novels"][0]["chapters_on_disk"], 2)
                self.assertEqual(get("/test/read"), [1, 100])
                self.assertEqual(get("/test/read/100")["text"], "正文")
                for path in ("/test/read/99", "/test/read/%2e%2e", "/%2e%2e/read", "/test/read/0"):
                    with self.assertRaises(HTTPError) as err:
                        get(path)
                    err.exception.close()
                    self.assertEqual(err.exception.code, 404)

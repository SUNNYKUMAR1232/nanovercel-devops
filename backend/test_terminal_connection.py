import json
import os
import runpy
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch


class TerminalConnectionTest(unittest.TestCase):
    def setUp(self):
        with patch.dict(os.environ, NANOVERCEL_AGENT_TOKEN="dummy",
                        NANOVERCEL_AGENT_SERVER="https://example.invalid"):
            worker = runpy.run_path(str(Path(__file__).with_name("machine-agent-worker.py")))
        self.connection = worker["TerminalConnection"]()
        self.client = self.connection.client = MagicMock()
        self.client.sock = None
        self.response = self.client.getresponse.return_value.__enter__.return_value
        self.response.status = 200

    def test_handshake_reset_then_reuse(self):
        def connect():
            if self.client.connect.call_count == 1:
                raise ConnectionResetError()
            self.client.sock = object()

        self.client.connect.side_effect = connect
        self.response.read.side_effect = [b'{"id":"job","command":"whoami"}', b'true', b'true']
        job = self.connection.post({})
        for chunk in [{"type": "out", "text": "nanovercel-agent\n"}, {"type": "exit", "code": 0}]:
            self.connection.post({"id": job["id"], "chunk": chunk})
        self.assertEqual(self.client.connect.call_count, 2)
        self.assertEqual(self.client.request.call_count, 3)
        self.assertEqual(json.loads(self.client.request.call_args.args[2])["chunk"]["code"], 0)

    def test_lost_ack_is_not_replayed(self):
        self.client.getresponse.side_effect = ConnectionResetError()
        with self.assertRaises(ConnectionResetError):
            self.connection.post({"id": "job", "chunk": {"type": "out", "text": "once"}})
        self.client.request.assert_called_once()
        self.assertTrue(self.client.close.called)

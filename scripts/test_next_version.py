import unittest

from next_version import next_version


class NextVersionTests(unittest.TestCase):
    def test_bumps(self):
        tags = ["v1.9.9", "v2.0.1", "v2.0.2-rc.1", "other"]
        self.assertEqual(next_version(tags, "Patch"), "v2.0.2")
        self.assertEqual(next_version(tags, "Minor"), "v2.1.0")
        self.assertEqual(next_version(tags, "Major"), "v3.0.0")

    def test_no_tags_and_invalid_bump(self):
        self.assertEqual(next_version([], "Minor"), "v0.1.0")
        with self.assertRaises(ValueError):
            next_version([], "unknown")


if __name__ == "__main__":
    unittest.main()

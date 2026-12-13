"""Tests for the Linux release toolchain image, release/toolchain/Dockerfile,
that need no Docker: they read the Dockerfile only.

Standard library only.
"""
import os
import re
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DOCKERFILE = os.path.join(ROOT, "release", "toolchain", "Dockerfile")


class ToolchainImageTest(unittest.TestCase):
    def setUp(self):
        with open(DOCKERFILE, encoding="utf-8") as f:
            self.text = f.read()

    def test_installs_the_llvm_tools_centurion_configures_with(self):
        # centurion's cmake/lint.cmake requires clang-format, and clang-tidy
        # when the compiler is Clang, under LLVM_ROOT/bin; configure fails
        # without them, before anything is built.
        for package in ("clang-format", "clang-tidy"):
            with self.subTest(package=package):
                self.assertRegex(
                    self.text, re.escape(package) + r"-\$\{LLVM_MAJOR\}"
                )


if __name__ == "__main__":
    unittest.main()

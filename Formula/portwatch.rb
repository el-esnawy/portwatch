# Source-build formula.
#
# This is the fallback for people who would rather compile, and the formula
# used to seed the tap before the first tagged release. Once a release exists,
# GoReleaser replaces the copy in el-esnawy/homebrew-tap with one that installs
# a prebuilt binary, which is what `brew install el-esnawy/tap/portwatch` uses.
#
# After tagging a release, refresh url + sha256 with:
#   scripts/update-formula.sh v0.1.0
class Portwatch < Formula
  desc "Interactive table of the ports open on your Mac, with one-key process close"
  homepage "https://github.com/el-esnawy/portwatch"
  url "https://github.com/el-esnawy/portwatch/archive/refs/tags/v0.1.0.tar.gz"
  sha256 "9a22afc006cfb4d3d65abdcb1f457d183c06005fdd1e494accfe460168f04146"
  license "MIT"
  head "https://github.com/el-esnawy/portwatch.git", branch: "main"

  depends_on "go" => :build
  # Socket and process state come from macOS libproc; there is no Linux port.
  depends_on :macos

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/portwatch"
  end

  test do
    assert_match "portwatch", shell_output("#{bin}/portwatch --version")

    # --list must work without a TTY, which is how it runs under brew test.
    output = shell_output("#{bin}/portwatch --list")
    assert_match "PORT", output

    assert_match "\"port\"", shell_output("#{bin}/portwatch --json")
  end
end

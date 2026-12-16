# Homebrew formula for Blue Slip (decision 0042). Install with:
#   brew tap DanielHreben/blueslip https://github.com/DanielHreben/blueslip
#   brew trust --formula danielhreben/blueslip/blueslip
#   brew install blueslip
class Blueslip < Formula
  desc "Asks AI coding agents why before they use your SSH keys"
  homepage "https://github.com/DanielHreben/blueslip"
  url "https://github.com/DanielHreben/blueslip/archive/refs/tags/v0.6.0.tar.gz"
  sha256 "3fb1879a3bf04d1cf16ed313646401d2985899a7d9f6fe8afe0a086f8de1570a"
  license "MIT"
  head "https://github.com/DanielHreben/blueslip.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    system "go", "build", *std_go_args(output: bin/"blueslip"), "./cmd/blueslip"
    # The notifier app is built from this binary; it needs cgo and Apple's command-line tools.
    ENV["CGO_ENABLED"] = "1"
    system "go", "build", *std_go_args(output: bin/"blueslip-notify"), "./cmd/blueslip-notify"
  end

  def caveats
    <<~EOS
      Run `blueslip install` now, and again after every `brew upgrade blueslip`:
      it links ssh, scp, sftp and git's signing through Blue Slip, and rebuilds
      ~/Applications/BlueSlip.app for the new version. `blueslip doctor` checks it.
    EOS
  end

  test do
    assert_match "usage: blueslip", shell_output("#{bin}/blueslip 2>&1", 2)
    assert_match "usage: blueslip-notify", shell_output("#{bin}/blueslip-notify help 2>&1", 2)
  end
end

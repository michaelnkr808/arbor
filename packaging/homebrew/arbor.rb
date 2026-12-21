class Arbor < Formula
  desc "Desk for the Claude Code agents you run in tmux"
  homepage "https://github.com/OWNER/arbor"
  url "https://github.com/OWNER/arbor/archive/refs/tags/vVERSION.tar.gz"
  sha256 "SHA256"
  license "MIT"

  depends_on "go" => :build
  depends_on :macos
  depends_on "tmux"

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/arbor"
  end

  test do
    assert_match "arbor #{version}", shell_output("#{bin}/arbor --version")
  end
end

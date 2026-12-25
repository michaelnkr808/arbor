class Arbor < Formula
  desc "Desk for the coding agents you run in tmux"
  homepage "https://arborcli.dev"
  license "MIT"

  depends_on "tmux"

  on_macos do
    on_arm do
      url "https://github.com/michaelnkr808/arbor/releases/download/vVERSION/arbor-macos-arm64.tar.gz"
      sha256 "SHA256_MACOS_ARM64"
    end
    on_intel do
      url "https://github.com/michaelnkr808/arbor/releases/download/vVERSION/arbor-macos-amd64.tar.gz"
      sha256 "SHA256_MACOS_AMD64"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/michaelnkr808/arbor/releases/download/vVERSION/arbor-linux-arm64.tar.gz"
      sha256 "SHA256_LINUX_ARM64"
    end
    on_intel do
      url "https://github.com/michaelnkr808/arbor/releases/download/vVERSION/arbor-linux-amd64.tar.gz"
      sha256 "SHA256_LINUX_AMD64"
    end
  end

  def install
    bin.install "arbor"
  end

  test do
    assert_match "arbor #{version}", shell_output("#{bin}/arbor --version")
  end
end

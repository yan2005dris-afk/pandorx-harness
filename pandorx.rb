# typed: false
# frozen_string_literal: true

# Homebrew formula for pandorx
class Pandorx < Formula
  desc "Governed multi-agent harness for coding agents"
  homepage "https://github.com/yan2005dris-afk/pandorx-harness"
  version "0.1.0"
  license "MIT"

  on_macos do
    if Hardware::CPU.intel?
      url "https://github.com/yan2005dris-afk/pandorx-harness/releases/download/v#{version}/pandorx_#{version}_darwin_amd64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end
    if Hardware::CPU.arm?
      url "https://github.com/yan2005dris-afk/pandorx-harness/releases/download/v#{version}/pandorx_#{version}_darwin_arm64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end
  end

  on_linux do
    if Hardware::CPU.intel?
      url "https://github.com/yan2005dris-afk/pandorx-harness/releases/download/v#{version}/pandorx_#{version}_linux_amd64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end
    if Hardware::CPU.arm?
      url "https://github.com/yan2005dris-afk/pandorx-harness/releases/download/v#{version}/pandorx_#{version}_linux_arm64.tar.gz"
      sha256 "0000000000000000000000000000000000000000000000000000000000000000"
    end
  end

  def install
    bin.install "pandorx"
  end

  test do
    assert_match "pandorx", shell_output("#{bin}/pandorx version")
  end
end

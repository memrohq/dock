class Dock < Formula
  desc "Run coding agents in isolated Linux workspaces"
  homepage "https://dock.memro.co"
  url "https://github.com/memrohq/dock/archive/refs/tags/v0.1.0-preview.2.tar.gz"
  version "0.1.0-preview.2"
  sha256 "bc5c50e0133f70c18ad9ba971fac3d648314f62ccd6ca1d0bd25809b33ba0b1f"
  license "Apache-2.0"
  depends_on :macos
  depends_on "go" => :build
  depends_on "lima"

  def install
    system "go", "build", "-trimpath", "-o", bin/"dock", "./cmd/dock"
    libexec.install "cmd", "internal", "scripts", "image", "go.mod", "go.sum", ".dockerignore"
  end

  def caveats
    "Run dock setup to provision the Lima VM before your first workspace."
  end

  test do
    assert_path_exists libexec/"scripts/setup-macos.sh"
  end
end

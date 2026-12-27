# Generate the tap formula from a published, immutable Dock source release.
tag, digest = ARGV
abort "usage: ruby scripts/homebrew.rb TAG SHA256" unless tag&.match?(/\Av[0-9][a-zA-Z0-9.-]*\z/) && digest&.match?(/\A[0-9a-f]{64}\z/)
puts <<~FORMULA
  class Dock < Formula
    desc "Run coding agents in isolated Linux workspaces"
    homepage "https://dock.memro.co"
    url "https://github.com/memrohq/dock/archive/refs/tags/#{tag}.tar.gz"
    version "#{tag.delete_prefix('v')}"
    sha256 "#{digest}"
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
FORMULA

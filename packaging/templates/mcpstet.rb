# Written by packaging in github.com/alx-chuong/mcpstet. Do not edit it by hand.
class Mcpstet < Formula
  desc "Holds back changes to the tools of MCP servers until you approve them"
  homepage "https://github.com/alx-chuong/mcpstet"
  version "{{.Version}}"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "{{.URL "darwin_arm64"}}"
      sha256 "{{.Sum "darwin_arm64"}}"
    end
    on_intel do
      url "{{.URL "darwin_amd64"}}"
      sha256 "{{.Sum "darwin_amd64"}}"
    end
  end

  on_linux do
    on_arm do
      url "{{.URL "linux_arm64"}}"
      sha256 "{{.Sum "linux_arm64"}}"
    end
    on_intel do
      url "{{.URL "linux_amd64"}}"
      sha256 "{{.Sum "linux_amd64"}}"
    end
  end

  def install
    bin.install "mcpstet"
    doc.install "THIRD-PARTY-NOTICES.txt"
  end

  def caveats
    <<~EOS
      Protected servers need this program to start. Before you uninstall it, run:
        mcpstet guard off --all
    EOS
  end

  test do
    assert_match "mcpstet v#{version}", shell_output("#{bin}/mcpstet --version")
  end
end

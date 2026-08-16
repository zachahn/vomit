BIN = "vomit"
LDFLAGS = "-s -w"
PROMPT = File.join(Dir.home, ".config", "vomit", "PROMPT.md")
EMBEDDED = "internal/config/prompt.md"
VERSION_FILE = "version.go"
VERSION_LINE = /^const version = ".*"$/

def gobin
  @gobin ||= begin
    bin = `go env GOBIN`.strip
    bin.empty? ? File.join(`go env GOPATH`.strip, "bin") : bin
  end
end

def newest_session
  return ENV["SESSION"] if ENV["SESSION"]

  row = `./#{BIN} list -n 1`.lines[1]
  abort "no sessions to show" if row.nil?
  row.split.first
end

task default: :build

desc "build #{BIN} in the working directory"
task :build do
  sh "go build -trimpath -ldflags '#{LDFLAGS}' -o #{BIN} ."
end

desc "list the sessions"
task run: :build do
  sh "./#{BIN} list"
end

desc "translate the last 3 turns of the newest session"
task demo: :build do
  sh "./#{BIN} tail #{newest_session} -n 3 -once"
end

desc "show what the last 3 turns would send to the model"
task dry: :build do
  sh "./#{BIN} tail #{newest_session} -n 3 -once -dry"
end

desc "run the tests"
task :test do
  sh "go test ./..."
end

desc "run go vet"
task :vet do
  sh "go vet ./..."
end

desc "strip comments and format"
task :fmt do
  sh "go run ./cmd/decomment ."
  sh "gofmt -l -w ."
end

desc "tidy go.mod"
task :tidy do
  sh "go mod tidy"
end

desc "copy #{PROMPT} over the embedded prompt"
task :pull do
  abort "nothing to copy from #{PROMPT}; run: #{BIN} init -prompt" unless File.size?(PROMPT)

  cp PROMPT, EMBEDDED
  if system("git diff --quiet -- #{EMBEDDED}")
    puts "#{EMBEDDED} already matches #{PROMPT}"
  else
    sh "git diff --stat -- #{EMBEDDED}"
  end
end

desc "set the version and commit it (V=1.2.3)"
task :version do
  given = ENV["V"].to_s.strip
  abort "usage: rake version V=1.2.3" if given.empty?

  semver = given.delete_prefix("v")
  unless semver.match?(/\A\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?\z/)
    abort "V must look like 1.2.3, not #{given}"
  end

  status = `git status --porcelain`
  abort "the working tree is not clean:\n#{status}" unless status.empty?

  line = %(const version = "v#{semver}")
  source = File.read(VERSION_FILE)
  abort "#{VERSION_FILE} has no const version line" unless source.match?(VERSION_LINE)
  abort "#{VERSION_FILE} already says v#{semver}" if source.include?(line)

  File.write(VERSION_FILE, source.sub(VERSION_LINE) { line })
  begin
    sh "go build ./..."
  rescue StandardError
    sh "git checkout -- #{VERSION_FILE}"
    raise
  end

  sh "git add #{VERSION_FILE}"
  sh "git commit -q -m 'Release v#{semver}'"
  sh "git log --oneline -1"
end

desc "install #{BIN} into the go bin directory"
task :install do
  sh "go install -trimpath -ldflags '#{LDFLAGS}' ."
  puts "installed #{File.join(gobin, BIN)}"
end

desc "remove the installed #{BIN}"
task :uninstall do
  rm_f File.join(gobin, BIN)
end

desc "remove the built #{BIN}"
task :clean do
  rm_f BIN
end

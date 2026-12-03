on open location incoming
    set helper to POSIX path of (path to resource "launcher.py")
    set commandLine to "export PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin; python3 " & quoted form of helper & " " & quoted form of incoming
    do shell script commandLine & " </dev/null >/dev/null 2>&1 &"
end open location

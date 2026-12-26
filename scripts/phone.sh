# The one rule for PHONE, for make up, make party and make practice. Sourced.
# phone_open VALUE is true for 1, on, yes and true, and false for off, 0, no, false
# and nothing. Any other word stops the launcher before it starts anything.
phone_open() {
  case "$1" in
    1 | on | yes | true) return 0 ;;
    "" | off | 0 | no | false) return 1 ;;
  esac
  echo "PHONE=$1 is not clear. Use PHONE=1 to open the network, or PHONE=off to keep it closed." >&2
  exit 1
}

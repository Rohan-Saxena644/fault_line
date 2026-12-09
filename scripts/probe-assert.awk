function timestamp(field) {
    sub(/^ms=/, "", field)
    return field + 0
}

$1 == "server" && $2 == "receive_begin" { receive_begin = timestamp($3) }
$1 == "server" && $2 == "received" { received = timestamp($3) }
$1 == "server" && $2 == "replied" { replied = $4 == "value=42" }
$1 == "server" && $2 == "queue_empty" { queue_empty = timestamp($3) }
$1 == "server" && $2 == "late_reply" && $4 == "error=ESRCH" { late = timestamp($3) }
$1 == "client" && $2 == "request" && $4 == "budget_ms=400" && $5 == "value=41" { request = timestamp($3) }
$1 == "client" && $2 == "reply" && $5 == "value=42" { reply = timestamp($3) }
$1 == "client" && $2 == "timeout" && $5 == "error=ETIMEDOUT" { timeout = timestamp($3) }

END {
    if (mode == "healthy") {
        pass = request && receive_begin && received >= request && reply >= received && replied && !timeout
    } else if (mode == "send") {
        pass = request && timeout >= request + 380 && receive_begin > timeout && queue_empty >= receive_begin && !received && !reply
    } else if (mode == "reply") {
        pass = request && receive_begin && received >= request && timeout >= request + 380 && timeout > received && late > timeout && !reply
    }
    if (!pass) {
        printf "FAIL %s: IPC result or target clock order differs from expectation\n", mode
        exit 1
    }
    printf "PASS %s\n", mode
}

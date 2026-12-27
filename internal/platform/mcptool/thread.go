package mcptool

// ThreadHeader names the thread beside a computer's own token, sent by the app on the computer. While a run with a token of
// its own goes on that thread Nexul refuses the call, and the agent asks the app again and gets the run's (ADR 0606). It can
// only have a call refused, so nobody gains by sending it.
const ThreadHeader = "X-Nexul-Thread"

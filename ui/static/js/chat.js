(function () {
  "use strict";

  const initial = document.getElementById("messages");
  if (!initial) {
    return;
  }
  const conversationID = initial.dataset.conversationId;
  if (!conversationID) {
    return;
  }

  const wsScheme = window.location.protocol === "https:" ? "wss:" : "ws:";
  const wsURL = `${wsScheme}//${window.location.host}/conversations/${encodeURIComponent(conversationID)}/ws`;
  const messagesURL = `/conversations/${encodeURIComponent(conversationID)}/messages`;

  let socket = null;
  let retryDelay = 500;
  let refreshTimer = null;
  let refreshInFlight = false;
  let refreshQueued = false;

  function replaceMessages(html) {
    const parsed = new DOMParser().parseFromString(html, "text/html");
    const incoming = parsed.querySelector("#messages");
    const current = document.getElementById("messages");
    if (!incoming || !current) {
      return;
    }
    current.replaceWith(document.importNode(incoming, true));
  }

  async function refreshMessages() {
    if (refreshInFlight) {
      refreshQueued = true;
      return;
    }
    refreshInFlight = true;
    try {
      const response = await fetch(messagesURL, {
        credentials: "same-origin",
        cache: "no-store",
      });
      if (!response.ok) {
        return;
      }
      replaceMessages(await response.text());
    } catch (_) {
      // The WebSocket or next POST will trigger another refresh.
    } finally {
      refreshInFlight = false;
      if (refreshQueued) {
        refreshQueued = false;
        scheduleRefresh();
      }
    }
  }

  function scheduleRefresh() {
    if (refreshTimer !== null) {
      return;
    }
    refreshTimer = window.setTimeout(function () {
      refreshTimer = null;
      refreshMessages();
    }, 100);
  }

  function connect() {
    socket = new WebSocket(wsURL);
    socket.addEventListener("open", function () {
      retryDelay = 500;
    });
    socket.addEventListener("message", function (event) {
      let payload;
      try {
        payload = JSON.parse(event.data);
      } catch (_) {
        return;
      }
      if (payload && payload.type === "messages") {
        scheduleRefresh();
      }
    });
    socket.addEventListener("close", function () {
      socket = null;
      const delay = retryDelay;
      retryDelay = Math.min(retryDelay * 2, 5000);
      window.setTimeout(connect, delay);
    });
    socket.addEventListener("error", function () {
      socket.close();
    });
  }

  connect();
})();

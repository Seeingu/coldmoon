export function createEmitter() {
  var listeners = Object.create(null);

  function on(event, fn) {
    if (!(event in listeners)) {
      listeners[event] = [];
    }
    listeners[event].push(fn);
    return function off() {
      if (!(event in listeners)) return;
      listeners[event] = listeners[event].filter(function (item) {
        return item !== fn;
      });
      if (listeners[event].length == 0) {
        delete listeners[event];
      }
    };
  }

  function once(event, fn) {
    var off = on(event, function () {
      off();
      return fn.apply(null, arguments);
    });
    return off;
  }

  function emit(event) {
    if (!(event in listeners)) {
      return 0;
    }
    var args = [];
    for (var i = 1; i < arguments.length; i++) {
      args.push(arguments[i]);
    }
    var snapshot = listeners[event].slice();
    for (var j = 0; j < snapshot.length; j++) {
      snapshot[j].apply(null, args);
    }
    return snapshot.length;
  }

  function count(event) {
    return event in listeners ? listeners[event].length : 0;
  }

  return { on: on, once: once, emit: emit, count: count };
}

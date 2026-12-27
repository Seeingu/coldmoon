export function waitForEvent(emitter, event) {
  return new Promise(function (resolve) {
    emitter.once(event, function () {
      var values = [];
      for (var i = 0; i < arguments.length; i++) {
        values.push(arguments[i]);
      }
      resolve(values);
    });
  });
}

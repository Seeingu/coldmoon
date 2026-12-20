const target = {
    message1: "hello",
    message2: "everyone",
};

const handler3 = {
    get(...args) {
        const [target, prop] = args;
        if (prop === "message2") {
            return "world";
        }
        return Reflect.get(...args);
    },
};

const proxy3 = new Proxy(target, handler3);

console.log(proxy3.message1); // hello
console.log(proxy3.message2); // world

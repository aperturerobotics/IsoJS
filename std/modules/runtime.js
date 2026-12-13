// The JavaScript half of the IsoJS module system: installs __ps_mod, which lowered modules call for their
// imports, over the host global __ps_mod_host, which resolves ids to compiled modules and values.
(function (global) {
  "use strict";
  const host = global.__ps_mod_host;
  const records = new Map();
  const values = new Map();

  function recordKey(id, kind) {
    return kind + "\u0000" + id;
  }

  function hostRequire(specifier) {
    if (typeof global.require === "function") {
      return global.require(specifier);
    }
    throw new Error("Cannot find module \"" + specifier + "\".");
  }

  function valueNamespace(id) {
    if (values.has(id)) {
      return values.get(id);
    }
    const value = host.value(id);
    let namespace = value;
    if (value === null || (typeof value !== "object" && typeof value !== "function")) {
      namespace = Object.create(null);
      Object.defineProperty(namespace, "default", { enumerable: true, value: value });
    } else if (!("default" in value)) {
      namespace = Object.create(value);
      Object.defineProperty(namespace, "default", { enumerable: true, value: value });
    }
    values.set(id, namespace);
    return namespace;
  }

  function instantiate(id, kind, tla) {
    const key = recordKey(id, kind);
    const existing = records.get(key);
    if (existing) {
      return existing.promise !== null ? existing.promise : existing.exports;
    }
    const exports = Object.create(null);
    const record = { exports: exports, promise: null };
    records.set(key, record);
    try {
      const factory = host.eval(id, kind);
      const result = kind === "json"
        ? factory(exports, JSON.parse, Object.defineProperty)
        : factory(api, exports);
      if (tla || (result !== null && typeof result === "object" && typeof result.then === "function")) {
        record.promise = Promise.resolve(result).then(function () {
          return exports;
        }, function (error) {
          records.delete(key);
          throw error;
        });
        return record.promise;
      }
    } catch (error) {
      records.delete(key);
      throw error;
    }
    return exports;
  }

  function resolve(referrer, specifier, kind) {
    const edge = host.lookup(String(referrer), String(specifier), kind);
    switch (edge.k) {
      case 0:
        return hostRequire(specifier);
      case 1:
        return instantiate(edge.id, kind, edge.tla === true);
      case 2:
        return valueNamespace(edge.id);
      case 3:
        throw new SyntaxError(edge.err);
      default:
        throw new Error("Unknown module descriptor for \"" + specifier + "\".");
    }
  }

  function importKind(options) {
    const attributes = options && (options.with || options.assert);
    if (attributes && attributes.type !== undefined) {
      if (attributes.type !== "json") {
        throw new TypeError("Unsupported import attribute type \"" + attributes.type + "\".");
      }
      return "json";
    }
    return "js";
  }

  const api = Object.freeze({
    require: function (referrer, specifier, kind) {
      return resolve(referrer, specifier, kind === "json" ? "json" : "js");
    },
    import: function (referrer, specifier, options) {
      try {
        return Promise.resolve(resolve(referrer, specifier, importKind(options)));
      } catch (error) {
        return Promise.reject(error);
      }
    },
    reexportAll: function (target, sources) {
      for (const source of sources) {
        for (const name of Object.keys(source)) {
          if (name === "default" || Object.prototype.hasOwnProperty.call(target, name)) {
            continue;
          }
          Object.defineProperty(target, name, {
            enumerable: true,
            get: function () {
              return source[name];
            },
          });
        }
      }
    },
  });

  Object.defineProperty(global, "__ps_mod", { value: api, configurable: false, enumerable: false, writable: false });
})(globalThis);

// Made-up shop data. customers_safe is a view without private fields.
const shop = db.getSiblingDB("shop");
const pick = (list) => list[Math.floor(Math.random() * list.length)];
const int = (max) => Math.floor(Math.random() * max);
const first = ["Ada", "Can", "Elif", "Mert", "Zeynep", "Tom", "Lena", "Omar"];
const last = ["Yilmaz", "Kaya", "Demir", "Smith", "Weber", "Costa"];

shop.customers.insertMany(
  Array.from({ length: 500 }, (_, i) => ({
    _id: i + 1,
    name: `${pick(first)} ${pick(last)}`,
    email: `customer${i + 1}@example.com`,
    phone: `+90 555 ${String(int(10000000)).padStart(7, "0")}`,
    city: pick(["Istanbul", "Ankara", "Izmir", "Berlin", "London"]),
    created_at: new Date(Date.now() - int(365) * 86400000),
  })),
);
shop.orders.insertMany(
  Array.from({ length: 2000 }, (_, i) => ({
    _id: i + 1,
    customer_id: int(500) + 1,
    total: int(50000) / 100,
    status: pick(["new", "paid", "shipped", "cancelled"]),
    created_at: new Date(Date.now() - int(90) * 86400000),
  })),
);
shop.coupons.insertMany(
  Array.from({ length: 50 }, (_, i) => ({
    _id: `SAVE${i + 1}`,
    percent: pick([5, 10, 20, 50]),
    used: int(100),
    active: Math.random() < 0.7,
  })),
);
shop.createView("customers_safe", "customers", [
  { $project: { name: 0, email: 0, phone: 0 } },
]);

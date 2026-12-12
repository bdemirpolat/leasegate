#!/bin/bash
# Starts a whole MongoDB cluster in one container, for tests only:
#   start.sh replset   3-member replica set on ports 27021-27023
#   start.sh sharded   config server, one shard and two mongos on 27031-27034
# Every process listens inside and outside on the same port, and the container
# is named localhost, so the addresses that members announce also work outside.
set -eu

head -c 756 /dev/urandom | base64 >/tmp/keyfile
chmod 400 /tmp/keyfile

member() { # port, then more mongod options
	local port=$1
	shift
	mkdir -p "/tmp/db$port"
	mongod --port "$port" --dbpath "/tmp/db$port" --keyFile /tmp/keyfile --bind_ip_all \
		--wiredTigerCacheSizeGB 0.25 --fork --logpath "/tmp/$port.log" "$@" >/dev/null
}

router() { # port
	mongos --port "$1" --configdb cfg/localhost:27031 --keyFile /tmp/keyfile --bind_ip_all \
		--fork --logpath "/tmp/$1.log" >/dev/null
}

# Runs JavaScript on one server. Without a user this works only until the first
# user exists (the localhost exception).
js() { mongosh --quiet --port "$1" "${@:3}" --eval "$2"; }

replica_set() { # port, name, members
	js "$1" "rs.initiate({ _id: '$2', members: $3 })"
	js "$1" "while (!db.hello().isWritablePrimary) sleep(100)"
}

# The same root user and the smallest admin role of docs/design.md section 12.
users() { # port
	js "$1" "db.getSiblingDB('admin').createUser({ user: 'root', pwd: 'root', roles: ['root'] })"
	js "$1" "
		const admin = db.getSiblingDB('admin')
		admin.createRole({ role: 'leasegateAdmin', roles: [], privileges: [
			{ resource: { db: '', collection: '' }, actions: ['createUser', 'dropUser', 'createRole',
				'dropRole', 'grantRole', 'revokeRole', 'viewUser', 'viewRole', 'changeOwnPassword'] },
			{ resource: { cluster: true }, actions: ['inprog', 'killop', 'invalidateUserCache'] },
			{ resource: { db: 'config', collection: 'mongos' }, actions: ['find'] },
		] })
		admin.createUser({ user: 'jit', pwd: 'jit', roles: ['leasegateAdmin'] })
	" -u root -p root --authenticationDatabase admin
}

case $1 in
replset)
	for port in 27021 27022 27023; do member "$port" --replSet rs; done
	replica_set 27021 rs "[{_id: 0, host: 'localhost:27021', priority: 2},
		{_id: 1, host: 'localhost:27022'}, {_id: 2, host: 'localhost:27023'}]"
	users 27021
	;;
sharded)
	member 27031 --configsvr --replSet cfg
	replica_set 27031 cfg "[{_id: 0, host: 'localhost:27031'}]"
	member 27032 --shardsvr --replSet shard
	replica_set 27032 shard "[{_id: 0, host: 'localhost:27032'}]"
	router 27033
	router 27034
	users 27033
	js 27033 "sh.addShard('shard/localhost:27032')" -u root -p root --authenticationDatabase admin
	;;
*)
	echo "usage: $0 replset|sharded" >&2
	exit 1
	;;
esac

touch /tmp/ready
exec tail -f /dev/null

package schema

const ID = "welcome"

func Steps() []string {
	return []string{v1}
}

const v1 = `
CREATE TABLE welcome (guild TEXT PRIMARY KEY, channel TEXT NOT NULL, message TEXT NOT NULL);`
